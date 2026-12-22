package windows

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

// The shell's Applications folder lists what the Start menu shows, with the
// names the user sees: also Store apps, which have no shortcut file. Its items
// are named by AppUserModelID and open as shell:AppsFolder\<id>.

const (
	appsFolderPrefix = `shell:AppsFolder\`
	maxListedApps    = 2000
	maxAppWindows    = 10

	coinitApartmentThreaded = 0x2
	gwOwner                 = 4
	gwlExStyle              = ^uintptr(19) // -20
	wsExToolWindow          = 0x80
	vtLPWSTR                = 31

	sigdnNormalDisplay         = 0x00000000
	sigdnParentRelativeParsing = 0x80018001

	vtQueryInterface      = 0
	vtItemBindToHandler   = 3
	vtItemGetDisplayName  = 5
	vtEnumItemsNext       = 3
	vtLinkGetPath         = 3
	vtLinkGetArguments    = 10
	vtPersistFileLoad     = 5
	vtPropertyStoreGetVal = 5
)

type propertyKey struct {
	fmtid comGUID
	pid   uint32
}

var (
	folderAppsFolder  = comGUID{0x1E87508D, 0x89C2, 0x42F0, [8]byte{0x8A, 0x7E, 0x64, 0x5A, 0x0F, 0x50, 0xCA, 0x58}}
	bhidEnumItems     = comGUID{0x94F60519, 0x2850, 0x4924, [8]byte{0xAA, 0x5A, 0xD1, 0x5E, 0x84, 0x86, 0x80, 0x39}}
	iidIShellItem     = comGUID{0x43826D1E, 0xE718, 0x42EE, [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
	iidIEnumItems     = comGUID{0x70629033, 0xE363, 0x4A28, [8]byte{0xA5, 0x67, 0x0D, 0xB7, 0x80, 0x06, 0xE6, 0xD7}}
	clsidShellLink    = comGUID{0x00021401, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidIShellLinkW    = comGUID{0x000214F9, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidIPersistFile   = comGUID{0x0000010B, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidIPropertyStore = comGUID{0x886D8EEB, 0x8CF2, 0x4446, [8]byte{0x8D, 0x02, 0xCD, 0xBA, 0x1D, 0xBD, 0xCF, 0x99}}
	pkeyAppUserModel  = propertyKey{comGUID{0x9F4C2855, 0x9F79, 0x4B39, [8]byte{0xA8, 0xD0, 0xE1, 0xD4, 0x2D, 0xE1, 0xD5, 0xF3}}, 5}

	procCoTaskMemFree               = modOle32.NewProc("CoTaskMemFree")
	procPropVariantClear            = modOle32.NewProc("PropVariantClear")
	procSHGetKnownFolderItem        = shell32.NewProc("SHGetKnownFolderItem")
	procSHGetPropertyStoreForWindow = shell32.NewProc("SHGetPropertyStoreForWindow")
	procGetApplicationUserModelID   = kernel32.NewProc("GetApplicationUserModelId")
	procGetWindowLongPtrW           = user32.NewProc("GetWindowLongPtrW")
)

// ListApps implements desktop.AppDirectory.
func (b *Bridge) ListApps(ctx context.Context) ([]desktop.InstalledApp, error) {
	return onShellThread(ctx, listStartApps)
}

// AppWindows implements desktop.AppDirectory.
func (b *Bridge) AppWindows(ctx context.Context, app desktop.InstalledApp) ([]desktop.WindowInfo, error) {
	return onShellThread(ctx, func() ([]desktop.WindowInfo, error) {
		want := identifyApp(app)
		var out []desktop.WindowInfo
		hwnd, _, _ := procGetTopWindow.Call(0)
		for hwnd != 0 && len(out) < maxAppWindows && ctx.Err() == nil {
			next, _, _ := procGetWindow.Call(hwnd, gwHwndNext)
			if info, ok := mainWindow(hwnd); ok && want.owns(windowIdentity(hwnd, info.ProcessID)) {
				out = append(out, info)
			}
			hwnd = next
		}
		return out, nil
	})
}

// onShellThread runs read on its own COM thread; ctx bounds the wait.
func onShellThread[T any](ctx context.Context, read func() (T, error)) (T, error) {
	type answer struct {
		value T
		err   error
	}
	done := make(chan answer, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded)
		if uint32(hr) == hresultSOK || uint32(hr) == hresultSFalse {
			defer func() { discardCOM(procCoUninitialize.Call()) }()
		}
		value, err := read()
		done <- answer{value, err}
	}()
	select {
	case got := <-done:
		return got.value, got.err
	case <-ctx.Done():
		var none T
		return none, ctx.Err()
	}
}

func listStartApps() ([]desktop.InstalledApp, error) {
	var folder unsafe.Pointer
	hr, _, _ := procSHGetKnownFolderItem.Call(
		uintptr(unsafe.Pointer(&folderAppsFolder)), 0, 0,
		uintptr(unsafe.Pointer(&iidIShellItem)), uintptr(unsafe.Pointer(&folder)))
	if comFailed(hr) || folder == nil {
		return nil, errors.New("desktop: the list of installed apps is unavailable")
	}
	defer comCall(folder, vtRelease)
	var items unsafe.Pointer
	if comFailed(comCall(folder, vtItemBindToHandler, 0, uintptr(unsafe.Pointer(&bhidEnumItems)),
		uintptr(unsafe.Pointer(&iidIEnumItems)), uintptr(unsafe.Pointer(&items)))) || items == nil {
		return nil, errors.New("desktop: the installed apps cannot be listed")
	}
	defer comCall(items, vtRelease)
	var apps []desktop.InstalledApp
	for len(apps) < maxListedApps {
		var item unsafe.Pointer
		if comCall(items, vtEnumItemsNext, 1, uintptr(unsafe.Pointer(&item)), 0) != hresultSOK || item == nil {
			break
		}
		name := itemName(item, sigdnNormalDisplay)
		id := itemName(item, sigdnParentRelativeParsing)
		comCall(item, vtRelease)
		if name != "" && id != "" {
			apps = append(apps, desktop.InstalledApp{Name: name, Launch: appsFolderPrefix + id})
		}
	}
	return apps, nil
}

func itemName(item unsafe.Pointer, kind uintptr) string {
	var text *uint16
	if comFailed(comCall(item, vtItemGetDisplayName, kind, uintptr(unsafe.Pointer(&text)))) || text == nil {
		return ""
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(text)))
	return utf16PtrText(text)
}

func utf16PtrText(text *uint16) string {
	const limit = 4096
	n := 0
	for n < limit && *(*uint16)(unsafe.Add(unsafe.Pointer(text), n*2)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(text, n))
}

// appIdentity is what tells the windows of one application from others.
type appIdentity struct {
	modelID string // AppUserModelID
	exe     string // absolute path of the executable
	// name is the application's name, compared with the executable's.
	name string
}

func identifyApp(app desktop.InstalledApp) appIdentity {
	want := appIdentity{name: app.Name}
	if len(app.Launch) > len(appsFolderPrefix) && strings.EqualFold(app.Launch[:len(appsFolderPrefix)], appsFolderPrefix) {
		want.modelID = app.Launch[len(appsFolderPrefix):]
		return want.withExplorer()
	}
	switch strings.ToLower(filepath.Ext(app.Launch)) {
	case ".url", ".appref-ms": // only the name tells
	default:
		want.exe, want.name = app.Launch, ""
	case ".lnk":
		var args string
		want.exe, args, want.modelID = readShortcut(app.Launch)
		if strings.TrimSpace(args) != "" {
			// The program is a host for this app (a web app's browser, an
			// updater): its other windows are not the app's.
			want.exe = ""
		}
	}
	return want.withExplorer()
}

// withExplorer names File Explorer's program: its shortcut has only an id,
// which its windows do not carry.
func (want appIdentity) withExplorer() appIdentity {
	if strings.EqualFold(want.modelID, "Microsoft.Windows.Explorer") {
		want.exe = filepath.Join(os.Getenv("SystemRoot"), "explorer.exe")
	}
	return want
}

func readShortcut(path string) (exe, args, modelID string) {
	var link unsafe.Pointer
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidShellLink)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIShellLinkW)), uintptr(unsafe.Pointer(&link)))
	if comFailed(hr) || link == nil {
		return "", "", ""
	}
	defer comCall(link, vtRelease)
	var file unsafe.Pointer
	if comFailed(comCall(link, vtQueryInterface, uintptr(unsafe.Pointer(&iidIPersistFile)), uintptr(unsafe.Pointer(&file)))) || file == nil {
		return "", "", ""
	}
	defer comCall(file, vtRelease)
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil || comFailed(comCall(file, vtPersistFileLoad, uintptr(unsafe.Pointer(name)), 0)) {
		return "", "", ""
	}
	buf := make([]uint16, 2048)
	if !comFailed(comCall(link, vtLinkGetPath, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0)) {
		exe = syscall.UTF16ToString(buf)
	}
	clear(buf)
	if !comFailed(comCall(link, vtLinkGetArguments, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))) {
		args = syscall.UTF16ToString(buf)
	}
	var store unsafe.Pointer
	if !comFailed(comCall(link, vtQueryInterface, uintptr(unsafe.Pointer(&iidIPropertyStore)), uintptr(unsafe.Pointer(&store)))) && store != nil {
		modelID = storedModelID(store)
		comCall(store, vtRelease)
	}
	return exe, args, modelID
}

func storedModelID(store unsafe.Pointer) string {
	var value uiaVariant // same layout as PROPVARIANT
	if comFailed(comCall(store, vtPropertyStoreGetVal, uintptr(unsafe.Pointer(&pkeyAppUserModel)), uintptr(unsafe.Pointer(&value)))) {
		return ""
	}
	defer procPropVariantClear.Call(uintptr(unsafe.Pointer(&value)))
	if value.VT != vtLPWSTR || value.BSTR == nil {
		return ""
	}
	return utf16PtrText(value.BSTR)
}

func windowIdentity(hwnd uintptr, pid uint32) appIdentity {
	var id appIdentity
	var store unsafe.Pointer
	hr, _, _ := procSHGetPropertyStoreForWindow.Call(hwnd, uintptr(unsafe.Pointer(&iidIPropertyStore)), uintptr(unsafe.Pointer(&store)))
	if !comFailed(hr) && store != nil {
		id.modelID = storedModelID(store)
		comCall(store, vtRelease)
	}
	handle, _, _ := procOpenProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
	if handle == 0 {
		return id
	}
	defer procCloseHandle.Call(handle)
	buf := make([]uint16, 2048)
	size := uint32(len(buf))
	if ok, _, _ := procQueryFullProcessImageNameW.Call(handle, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); ok != 0 {
		id.exe = syscall.UTF16ToString(buf[:size])
	}
	if id.modelID == "" {
		clear(buf)
		size = uint32(len(buf))
		if rc, _, _ := procGetApplicationUserModelID.Call(handle, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&buf[0]))); rc == 0 {
			id.modelID = syscall.UTF16ToString(buf)
		}
	}
	return id
}

// owns reports whether window belongs to the application.
func (want appIdentity) owns(window appIdentity) bool {
	if want.modelID != "" && strings.EqualFold(want.modelID, window.modelID) {
		return true
	}
	// An installed web app runs in its browser's process.
	if strings.Contains(strings.ToLower(window.modelID), "._crx_") || window.exe == "" {
		return false
	}
	exe := strings.ToLower(filepath.Clean(window.exe))
	base := filepath.Base(exe)
	// Without an id of its own, a program is listed by its path below a known
	// folder: {GUID}\Notepad++\notepad++.exe.
	if strings.HasPrefix(want.modelID, "{") {
		if _, below, ok := strings.Cut(strings.ToLower(want.modelID), `}\`); ok && strings.HasSuffix(exe, `\`+below) {
			return true
		}
	}
	if want.exe != "" {
		target := strings.ToLower(filepath.Clean(want.exe))
		if exe == target {
			return true
		}
		// A launcher starts the current version from a folder below its own,
		// and system programs can have moved to a Store package.
		if base == filepath.Base(target) &&
			(strings.HasPrefix(exe, filepath.Dir(target)+`\`) || inWindowsFolder(target)) {
			return true
		}
	}
	return want.name != "" && strings.EqualFold(strings.TrimSuffix(base, ".exe"), strings.ReplaceAll(want.name, " ", ""))
}

func inWindowsFolder(path string) bool {
	root := os.Getenv("SystemRoot")
	return root != "" && strings.HasPrefix(path, strings.ToLower(filepath.Clean(root))+`\`)
}

// mainWindow describes hwnd if it is an application's main window, minimized
// ones included.
func mainWindow(hwnd uintptr) (desktop.WindowInfo, bool) {
	if visible, _, _ := procIsWindowVisible.Call(hwnd); visible == 0 || isWindowCloaked(hwnd) || isShellWindowClass(windowClassName(hwnd)) {
		return desktop.WindowInfo{}, false
	}
	if owner, _, _ := procGetWindow.Call(hwnd, gwOwner); owner != 0 {
		return desktop.WindowInfo{}, false
	}
	if style, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle); style&wsExToolWindow != 0 {
		return desktop.WindowInfo{}, false
	}
	var pid uint32
	_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	title := windowTitle(hwnd)
	if strings.TrimSpace(title) == "" || appProcesses.contains(pid) {
		return desktop.WindowInfo{}, false
	}
	return desktop.WindowInfo{ID: formatWindowID(hwnd), Title: title, ProcessID: pid, ProcessName: processName(pid)}, true
}
