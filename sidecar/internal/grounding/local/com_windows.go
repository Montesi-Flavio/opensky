//go:build windows

package local

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

var (
	ole32    = syscall.NewLazyDLL("ole32.dll")
	oleaut32 = syscall.NewLazyDLL("oleaut32.dll")
	combase  = syscall.NewLazyDLL("combase.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procCoInitializeEx            = ole32.NewProc("CoInitializeEx")
	procCoCreateInstance          = ole32.NewProc("CoCreateInstance")
	procSysFreeString             = oleaut32.NewProc("SysFreeString")
	procSysStringLen              = oleaut32.NewProc("SysStringLen")
	procRoGetActivationFactory    = combase.NewProc("RoGetActivationFactory")
	procWindowsCreateString       = combase.NewProc("WindowsCreateString")
	procWindowsDeleteString       = combase.NewProc("WindowsDeleteString")
	procWindowsGetStringRawBuffer = combase.NewProc("WindowsGetStringRawBuffer")
	procRtlMoveMemory             = kernel32.NewProc("RtlMoveMemory")
)

const (
	coinitMultithreaded = 0x0
	clsctxInprocServer  = 0x1
	sFalse              = 1
)

// comObject is a COM interface pointer: its first word is the vtable. Out
// parameters are declared as *comObject so no uintptr is ever turned back
// into a pointer.
type comObject struct {
	vtbl *[512]uintptr
}

// call invokes vtable method index with the object as first argument.
func (o *comObject) call(index int, args ...uintptr) error {
	all := make([]uintptr, 0, len(args)+1)
	all = append(all, uintptr(unsafe.Pointer(o)))
	all = append(all, args...)
	hr, _, _ := syscall.SyscallN(o.vtbl[index], all...)
	if int32(hr) < 0 {
		return hresultError(hr)
	}
	return nil
}

func (o *comObject) release() {
	if o != nil {
		_ = o.call(2)
	}
}

func (o *comObject) queryInterface(iid *syscall.GUID) (*comObject, error) {
	var out *comObject
	if err := o.call(0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out))); err != nil {
		return nil, err
	}
	return out, nil
}

type hresultError uintptr

func (e hresultError) Error() string {
	return fmt.Sprintf("HRESULT 0x%08X", uint32(e))
}

// mustGUID parses a GUID in its canonical text form; it panics on a typo,
// which the package tests catch.
func mustGUID(s string) syscall.GUID {
	var g syscall.GUID
	var d4 [8]byte
	n, err := fmt.Sscanf(s, "%08x-%04x-%04x-%02x%02x-%02x%02x%02x%02x%02x%02x",
		&g.Data1, &g.Data2, &g.Data3, &d4[0], &d4[1], &d4[2], &d4[3], &d4[4], &d4[5], &d4[6], &d4[7])
	if err != nil || n != 11 {
		panic("local: bad GUID " + s)
	}
	g.Data4 = d4
	return g
}

// comWorker is one OS thread joined to the multithreaded apartment for the
// life of the process. Running every call there keeps the apartment, and
// the WinRT factories it caches, alive between calls: a thread per call tears
// the apartment down when it exits and the next activation can then fail
// with CO_E_SERVER_STOPPING.
var comWorker struct {
	once    sync.Once
	jobs    chan func()
	initErr error
}

func startCOMWorker() {
	comWorker.jobs = make(chan func())
	ready := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded)
		if int32(hr) < 0 {
			comWorker.initErr = fmt.Errorf("CoInitializeEx: %w", hresultError(hr))
		}
		close(ready)
		for job := range comWorker.jobs {
			job()
		}
	}()
	<-ready
}

// onCOMThread runs fn on the COM worker thread, one call at a time. If ctx
// ends first the call returns ctx's error while fn finishes in the
// background (UI Automation and OCR calls cannot be interrupted), and the
// next call waits for it.
func onCOMThread(ctx context.Context, fn func() error) error {
	comWorker.once.Do(startCOMWorker)
	if comWorker.initErr != nil {
		return comWorker.initErr
	}
	done := make(chan error, 1)
	job := func() { done <- fn() }
	select {
	case comWorker.jobs <- job:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// copyUTF16 copies n UTF-16 units starting at the foreign address p.
func copyUTF16(p uintptr, n int) string {
	if p == 0 || n <= 0 {
		return ""
	}
	buf := make([]uint16, n)
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), p, uintptr(n*2))
	return syscall.UTF16ToString(buf)
}

// bstrString converts and frees a BSTR.
func bstrString(b *uint16) string {
	if b == nil {
		return ""
	}
	defer procSysFreeString.Call(uintptr(unsafe.Pointer(b)))
	n, _, _ := procSysStringLen.Call(uintptr(unsafe.Pointer(b)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(unsafe.Slice(b, int(n)))
}

// hstring is a WinRT string handle.
type hstring uintptr

func newHString(s string) (hstring, error) {
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	var h hstring
	hr, _, _ := procWindowsCreateString.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&h)))
	if int32(hr) < 0 {
		return 0, fmt.Errorf("WindowsCreateString: %w", hresultError(hr))
	}
	return h, nil
}

func (h hstring) String() string {
	if h == 0 {
		return ""
	}
	var n uint32
	p, _, _ := procWindowsGetStringRawBuffer.Call(uintptr(h), uintptr(unsafe.Pointer(&n)))
	return copyUTF16(p, int(n))
}

func (h hstring) free() {
	if h != 0 {
		procWindowsDeleteString.Call(uintptr(h))
	}
}

// activationFactory returns the WinRT factory or statics interface iid of
// the runtime class className.
func activationFactory(className string, iid *syscall.GUID) (*comObject, error) {
	name, err := newHString(className)
	if err != nil {
		return nil, err
	}
	defer name.free()
	var out *comObject
	hr, _, _ := procRoGetActivationFactory.Call(uintptr(name), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	if int32(hr) < 0 {
		return nil, fmt.Errorf("RoGetActivationFactory(%s): %w", className, hresultError(hr))
	}
	return out, nil
}
