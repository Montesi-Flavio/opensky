package windows

import (
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// ownProcessesTTL bounds how long a process snapshot is reused. Captures run
// about once a second; a popup process started since the last snapshot is
// picked up on the next refresh.
const ownProcessesTTL = time.Second

// ownProcesses recognises iCode Dive's own windows: the app that started the
// sidecar (its parent) and the other processes that app started. The Flutter
// shell runs the Dive Bar, Overlay and Confirm Pill each in a child process,
// so a parent-PID check alone takes the Bar for the user's active window.
type ownProcesses struct {
	parent uint32
	self   uint32
	// children lists the parent's other children; nil until the first
	// lookup. snapshot is replaceable in tests.
	snapshot  func() (map[uint32]uint32, error)
	mu        sync.Mutex
	children  map[uint32]bool
	refreshed time.Time
}

var appProcesses = &ownProcesses{
	parent:   uint32(os.Getppid()),
	self:     uint32(os.Getpid()),
	snapshot: processParents,
}

// contains reports whether pid is the parent app or one of its children.
func (o *ownProcesses) contains(pid uint32) bool {
	if o == nil || o.parent == 0 || pid == 0 {
		return false
	}
	if pid == o.parent {
		return true
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.children == nil || time.Since(o.refreshed) > ownProcessesTTL {
		o.refresh()
	}
	return o.children[pid]
}

func (o *ownProcesses) refresh() {
	o.refreshed = time.Now()
	parents, err := o.snapshot()
	if err != nil {
		// Keep the previous list: better a stale list than treating the
		// Bar as the user's window.
		if o.children == nil {
			o.children = map[uint32]bool{}
		}
		return
	}
	children := make(map[uint32]bool)
	for pid, parent := range parents {
		if parent == o.parent && pid != o.self {
			children[pid] = true
		}
	}
	o.children = children
}

// processParents maps every running process to its parent.
func processParents() (map[uint32]uint32, error) {
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer syscall.CloseHandle(snapshot)
	var entry syscall.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := syscall.Process32First(snapshot, &entry); err != nil {
		return nil, err
	}
	parents := make(map[uint32]uint32)
	for {
		parents[entry.ProcessID] = entry.ParentProcessID
		if err := syscall.Process32Next(snapshot, &entry); err != nil {
			break
		}
	}
	return parents, nil
}
