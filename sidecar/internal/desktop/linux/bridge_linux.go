//go:build linux

package linux

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/xgb"
	"github.com/BurntSushi/xgb/xproto"
	"github.com/BurntSushi/xgb/xtest"
	"github.com/godbus/dbus/v5"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

const (
	x11CursorNormal = 0
	x11WaitPoll     = 250 * time.Millisecond
)

type atoms struct {
	activeWindow xproto.Atom
	wmName       xproto.Atom
	utf8String   xproto.Atom
	wmPid        xproto.Atom
	wmState      xproto.Atom
	stateHidden  xproto.Atom
	clientList   xproto.Atom
}

type keyDef struct {
	keycode xproto.Keycode
	shift   bool
}

type Bridge struct {
	mu        sync.Mutex
	atspiMu   sync.Mutex
	atspiConn *dbus.Conn
	conn      *xgb.Conn
	setup     *xproto.SetupInfo
	screen    *xproto.ScreenInfo
	root      xproto.Window
	atoms     atoms

	width, height int
	dpiScale      float64
	bpp           int
	scanlinePad   int
	redMask       uint32
	greenMask     uint32
	blueMask      uint32

	minKeycode xproto.Keycode
	maxKeycode xproto.Keycode
	keymap     map[xproto.Keysym]keyDef
	keymapLen  int

	spareKeycode xproto.Keycode
	remapKeysym  xproto.Keysym
}

// New connects to the X11 display and verifies the XTEST input extension.
func New() (desktop.Bridge, error) {
	conn, err := xgb.NewConn()
	if err != nil {
		return nil, fmt.Errorf("desktop: connect to X11 display: %w", err)
	}
	setup := xproto.Setup(conn)
	if setup == nil || len(setup.Roots) == 0 {
		conn.Close()
		return nil, errors.New("desktop: X11 setup has no screens")
	}
	screenIdx := conn.DefaultScreen
	if screenIdx < 0 || screenIdx >= len(setup.Roots) {
		screenIdx = 0
	}
	screen := &setup.Roots[screenIdx]
	if err := xtest.Init(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("desktop: XTEST extension unavailable: %w", err)
	}

	b := &Bridge{
		conn:       conn,
		setup:      setup,
		screen:     screen,
		root:       screen.Root,
		width:      int(screen.WidthInPixels),
		height:     int(screen.HeightInPixels),
		dpiScale:   1.0,
		minKeycode: setup.MinKeycode,
		maxKeycode: setup.MaxKeycode,
		keymap:     make(map[xproto.Keysym]keyDef),
	}
	if screen.WidthInMillimeters > 0 && screen.HeightInMillimeters > 0 {
		dpiX := float64(screen.WidthInPixels) / (float64(screen.WidthInMillimeters) / 25.4)
		if dpiX > 20 && dpiX < 1000 {
			b.dpiScale = dpiX / 96.0
		}
	}
	if err := b.initAtoms(); err != nil {
		conn.Close()
		return nil, err
	}
	if err := b.initPixelFormat(); err != nil {
		conn.Close()
		return nil, err
	}
	return b, nil
}

func (b *Bridge) initAtoms() error {
	names := map[string]*xproto.Atom{
		"_NET_ACTIVE_WINDOW":   &b.atoms.activeWindow,
		"_NET_WM_NAME":         &b.atoms.wmName,
		"UTF8_STRING":          &b.atoms.utf8String,
		"_NET_WM_PID":          &b.atoms.wmPid,
		"_NET_WM_STATE":        &b.atoms.wmState,
		"_NET_WM_STATE_HIDDEN": &b.atoms.stateHidden,
		"_NET_CLIENT_LIST":     &b.atoms.clientList,
	}
	for name, target := range names {
		reply, err := xproto.InternAtom(b.conn, false, uint16(len(name)), name).Reply()
		if err != nil {
			return fmt.Errorf("desktop: intern atom %s: %w", name, err)
		}
		if reply == nil || reply.Atom == 0 {
			return fmt.Errorf("desktop: intern atom %s returned no atom", name)
		}
		*target = reply.Atom
	}
	return nil
}

func (b *Bridge) initPixelFormat() error {
	depth := b.screen.RootDepth
	bpp := 0
	for _, format := range b.setup.PixmapFormats {
		if format.Depth == depth {
			bpp = int(format.BitsPerPixel)
			b.scanlinePad = int(format.ScanlinePad)
			break
		}
	}
	if bpp == 0 {
		return fmt.Errorf("desktop: no X11 pixmap format for root depth %d", depth)
	}
	b.bpp = bpp
	if b.scanlinePad <= 0 {
		b.scanlinePad = 32
	}
	for _, depthInfo := range b.screen.AllowedDepths {
		if depthInfo.Depth != depth {
			continue
		}
		for _, visual := range depthInfo.Visuals {
			if visual.VisualId == b.screen.RootVisual {
				b.redMask = visual.RedMask
				b.greenMask = visual.GreenMask
				b.blueMask = visual.BlueMask
				break
			}
		}
	}
	if b.redMask == 0 && b.greenMask == 0 && b.blueMask == 0 {
		if bpp == 32 {
			b.redMask, b.greenMask, b.blueMask = 0xff0000, 0x00ff00, 0x0000ff
		}
	}
	return nil
}

func parseWindowID(id string) (xproto.Window, error) {
	trimmed := strings.TrimSpace(id)
	trimmed = strings.TrimPrefix(trimmed, "0x")
	trimmed = strings.TrimPrefix(trimmed, "0X")
	value, err := strconv.ParseUint(trimmed, 16, 32)
	if err != nil || value == 0 {
		return 0, fmt.Errorf("desktop: invalid window id %q", id)
	}
	return xproto.Window(value), nil
}

func formatWindowID(win xproto.Window) string {
	return fmt.Sprintf("0x%X", uint32(win))
}

func (b *Bridge) getPropertyLocked(win xproto.Window, prop xproto.Atom, typ xproto.Atom, length uint32) ([]byte, xproto.Atom, byte, error) {
	reply, err := xproto.GetProperty(b.conn, false, win, prop, typ, 0, length).Reply()
	if err != nil {
		return nil, 0, 0, err
	}
	if reply == nil {
		return nil, 0, 0, errors.New("empty X11 property reply")
	}
	return reply.Value, reply.Type, reply.Format, nil
}

func (b *Bridge) activeWindowLocked() (xproto.Window, error) {
	if value, _, _, err := b.getPropertyLocked(b.root, b.atoms.activeWindow, xproto.AtomWindow, 1); err == nil && len(value) >= 4 {
		win := xproto.Window(binary.LittleEndian.Uint32(value[:4]))
		if win != 0 && win != b.root && b.windowViewableLocked(win) {
			return win, nil
		}
	}
	reply, err := xproto.GetInputFocus(b.conn).Reply()
	if err != nil {
		return 0, fmt.Errorf("desktop: get X11 input focus: %w", err)
	}
	if reply == nil || reply.Focus == 0 || reply.Focus == xproto.InputFocusNone || reply.Focus == xproto.InputFocusPointerRoot || reply.Focus == b.root {
		return 0, errors.New("desktop: no active window")
	}
	win := reply.Focus
	for i := 0; i < 32; i++ {
		tree, err := xproto.QueryTree(b.conn, win).Reply()
		if err != nil || tree == nil {
			break
		}
		if tree.Parent == b.root {
			return win, nil
		}
		if tree.Parent == 0 || tree.Parent == win {
			break
		}
		win = tree.Parent
	}
	return win, nil
}

func (b *Bridge) windowViewableLocked(win xproto.Window) bool {
	attrs, err := xproto.GetWindowAttributes(b.conn, win).Reply()
	return err == nil && attrs != nil && attrs.MapState == xproto.MapStateViewable
}

func (b *Bridge) windowHiddenLocked(win xproto.Window) bool {
	value, _, format, err := b.getPropertyLocked(win, b.atoms.wmState, xproto.AtomAny, 64)
	if err != nil || format != 32 || len(value) < 4 {
		return false
	}
	for i := 0; i+4 <= len(value); i += 4 {
		if xproto.Atom(binary.LittleEndian.Uint32(value[i:i+4])) == b.atoms.stateHidden {
			return true
		}
	}
	return false
}

func (b *Bridge) windowTitleLocked(win xproto.Window) string {
	if value, _, _, err := b.getPropertyLocked(win, b.atoms.wmName, b.atoms.utf8String, 512); err == nil && len(value) > 0 {
		return strings.TrimRight(string(value), "\x00")
	}
	if value, _, _, err := b.getPropertyLocked(win, b.atoms.wmName, xproto.AtomAny, 512); err == nil && len(value) > 0 {
		return strings.TrimRight(string(value), "\x00")
	}
	if value, _, _, err := b.getPropertyLocked(win, xproto.AtomWmName, xproto.AtomAny, 512); err == nil && len(value) > 0 {
		return strings.TrimRight(string(value), "\x00")
	}
	return ""
}

func (b *Bridge) windowPIDLocked(win xproto.Window) uint32 {
	value, _, format, err := b.getPropertyLocked(win, b.atoms.wmPid, xproto.AtomAny, 1)
	if err != nil || format != 32 || len(value) < 4 {
		return 0
	}
	return binary.LittleEndian.Uint32(value[:4])
}

func processName(pid uint32) string {
	if pid == 0 {
		return ""
	}
	data, err := os.ReadFile(filepath.Join("/proc", strconv.FormatUint(uint64(pid), 10), "comm"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func (b *Bridge) windowInfoLocked(win xproto.Window) (desktop.WindowInfo, error) {
	if win == 0 || win == b.root {
		return desktop.WindowInfo{}, errors.New("desktop: no active window")
	}
	if b.windowHiddenLocked(win) {
		return desktop.WindowInfo{}, errors.New("desktop: window is minimized")
	}
	attrs, err := xproto.GetWindowAttributes(b.conn, win).Reply()
	if err != nil {
		return desktop.WindowInfo{}, fmt.Errorf("desktop: window attributes: %w", err)
	}
	if attrs == nil {
		return desktop.WindowInfo{}, errors.New("desktop: window attributes unavailable")
	}
	if attrs.MapState != xproto.MapStateViewable {
		return desktop.WindowInfo{}, errors.New("desktop: window is not visible")
	}
	geom, err := xproto.GetGeometry(b.conn, xproto.Drawable(win)).Reply()
	if err != nil {
		return desktop.WindowInfo{}, fmt.Errorf("desktop: window geometry: %w", err)
	}
	if geom == nil || geom.Width == 0 || geom.Height == 0 {
		return desktop.WindowInfo{}, errors.New("desktop: window has invalid dimensions")
	}
	translated, err := xproto.TranslateCoordinates(b.conn, win, b.root, 0, 0).Reply()
	if err != nil {
		return desktop.WindowInfo{}, fmt.Errorf("desktop: translate window coordinates: %w", err)
	}
	if translated == nil {
		return desktop.WindowInfo{}, errors.New("desktop: window coordinates unavailable")
	}
	pid := b.windowPIDLocked(win)
	return desktop.WindowInfo{
		ID:          formatWindowID(win),
		Title:       b.windowTitleLocked(win),
		ProcessID:   pid,
		ProcessName: processName(pid),
		Rect: desktop.Rect{
			X:      int(translated.DstX),
			Y:      int(translated.DstY),
			Width:  int(geom.Width),
			Height: int(geom.Height),
		},
		DPIScale: b.dpiScale,
	}, nil
}

func (b *Bridge) ActiveWindow(ctx context.Context) (desktop.WindowInfo, error) {
	if err := ctx.Err(); err != nil {
		return desktop.WindowInfo{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	win, err := b.activeWindowLocked()
	if err != nil {
		return desktop.WindowInfo{}, err
	}
	return b.windowInfoLocked(win)
}

// ListWindows enumerates EWMH top-level client windows, falling back to
// descendants of the X11 root when the window manager does not publish
// _NET_CLIENT_LIST (for example Weston/XWayland on WSLg).
func (b *Bridge) ListWindows(ctx context.Context) ([]desktop.WindowInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	value, _, format, err := b.getPropertyLocked(b.root, b.atoms.clientList, xproto.AtomWindow, 512)
	if err == nil && format == 32 {
		capacity := len(value) / 4
		if capacity > 50 {
			capacity = 50
		}
		out := make([]desktop.WindowInfo, 0, capacity)
		for i := 0; i+4 <= len(value) && len(out) < 50; i += 4 {
			win := xproto.Window(binary.LittleEndian.Uint32(value[i : i+4]))
			if info, infoErr := b.windowInfoLocked(win); infoErr == nil {
				out = append(out, info)
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	if out := b.listWindowsTreeLocked(); len(out) > 0 {
		return out, nil
	}
	active, activeErr := b.activeWindowLocked()
	if activeErr != nil {
		return nil, nil
	}
	if info, infoErr := b.windowInfoLocked(active); infoErr == nil {
		return []desktop.WindowInfo{info}, nil
	}
	return nil, nil
}

func (b *Bridge) listWindowsTreeLocked() []desktop.WindowInfo {
	tree, err := xproto.QueryTree(b.conn, b.root).Reply()
	if err != nil || tree == nil {
		return nil
	}
	out := make([]desktop.WindowInfo, 0, 8)
	visited := 0
	var walk func(win xproto.Window, depth int)
	walk = func(win xproto.Window, depth int) {
		if win == 0 || win == b.root || depth > 2 || visited >= 256 || len(out) >= 50 {
			return
		}
		visited++
		if info, err := b.windowInfoLocked(win); err == nil &&
			strings.TrimSpace(info.Title) != "" &&
			info.Rect.Width >= 64 && info.Rect.Height >= 40 {
			out = append(out, info)
			// A client window can contain child widgets; do not recurse into it.
			return
		}
		children, err := xproto.QueryTree(b.conn, win).Reply()
		if err != nil || children == nil {
			return
		}
		for _, child := range children.Children {
			if len(out) >= 50 || visited >= 256 {
				return
			}
			walk(child, depth+1)
		}
	}
	for _, child := range tree.Children {
		if len(out) >= 50 || visited >= 256 {
			break
		}
		walk(child, 0)
	}
	return out
}

func (b *Bridge) FocusWindow(ctx context.Context, windowID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	win, err := parseWindowID(windowID)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, err := b.windowInfoLocked(win); err != nil {
		return err
	}
	event := xproto.ClientMessageEvent{
		Format: 32,
		Window: win,
		Type:   b.atoms.activeWindow,
		Data:   xproto.ClientMessageDataUnionData32New([]uint32{2, uint32(xproto.TimeCurrentTime), 0, 0, 0}),
	}
	mask := uint32(xproto.EventMaskSubstructureRedirect | xproto.EventMaskSubstructureNotify)
	if err := xproto.SendEventChecked(b.conn, false, b.root, mask, string(event.Bytes())).Check(); err != nil {
		return fmt.Errorf("desktop: activate window: %w", err)
	}
	_ = xproto.ConfigureWindowChecked(b.conn, win, xproto.ConfigWindowStackMode, []uint32{uint32(xproto.StackModeAbove)}).Check()
	_ = xproto.SetInputFocusChecked(b.conn, 1, win, xproto.TimeCurrentTime).Check()
	b.conn.Sync()

	// Activation is asynchronous: wait briefly for the window manager or the
	// X server to make the requested window active, and fail closed if focus
	// stayed elsewhere (for example a compositor that ignores _NET_ACTIVE_WINDOW).
	deadline := time.Now().Add(350 * time.Millisecond)
	for {
		if active, activeErr := b.activeWindowLocked(); activeErr == nil && active == win {
			return nil
		}
		if !time.Now().Before(deadline) {
			activeID := "none"
			if active, activeErr := b.activeWindowLocked(); activeErr == nil {
				activeID = formatWindowID(active)
			}
			return fmt.Errorf("desktop: window %s did not become active (active=%s); the window manager may not support programmatic activation", formatWindowID(win), activeID)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}

// captureWindowDrawable reads the window itself when the X server allows it.
// XWayland and some compositors reject root-window GetImage (BadMatch), while
// per-window capture works and also avoids unrelated overlapping windows.
func (b *Bridge) captureWindowDrawable(info desktop.WindowInfo) (*image.RGBA, error) {
	win, err := parseWindowID(info.ID)
	if err != nil {
		return nil, err
	}
	if info.Rect.Width <= 0 || info.Rect.Height <= 0 || info.Rect.Width > 65535 || info.Rect.Height > 65535 {
		return nil, errors.New("desktop: invalid window capture size")
	}
	reply, err := xproto.GetImage(
		b.conn,
		xproto.ImageFormatZPixmap,
		xproto.Drawable(win),
		0,
		0,
		uint16(info.Rect.Width),
		uint16(info.Rect.Height),
		^uint32(0),
	).Reply()
	if err != nil {
		return nil, err
	}
	if reply == nil {
		return nil, errors.New("desktop: X11 window GetImage returned no image")
	}
	bytesPerPixel := (b.bpp + 7) / 8
	bytesPerRow := ((info.Rect.Width*b.bpp + b.scanlinePad - 1) / b.scanlinePad) * (b.scanlinePad / 8)
	img, err := x11ImageToRGBA(reply.Data, info.Rect.Width, info.Rect.Height, bytesPerPixel, bytesPerRow, b.redMask, b.greenMask, b.blueMask)
	if err != nil {
		return nil, err
	}
	return img, nil
}

func (b *Bridge) captureLocked(info desktop.WindowInfo) (image.Image, error) {
	if info.Rect.Width <= 0 || info.Rect.Height <= 0 {
		return nil, errors.New("desktop: window has invalid dimensions")
	}
	if img, err := b.captureWindowDrawable(info); err == nil && img != nil {
		return img, nil
	}
	x0, y0 := info.Rect.X, info.Rect.Y
	x1, y1 := x0+info.Rect.Width, y0+info.Rect.Height
	cx0, cy0 := maxInt(x0, 0), maxInt(y0, 0)
	cx1, cy1 := minInt(x1, b.width), minInt(y1, b.height)
	if cx0 >= cx1 || cy0 >= cy1 {
		return nil, errors.New("desktop: window is outside the X11 screen")
	}
	cw, ch := cx1-cx0, cy1-cy0
	reply, err := xproto.GetImage(
		b.conn,
		xproto.ImageFormatZPixmap,
		xproto.Drawable(b.root),
		int16(cx0),
		int16(cy0),
		uint16(cw),
		uint16(ch),
		^uint32(0),
	).Reply()
	if err != nil {
		return nil, fmt.Errorf("desktop: X11 GetImage: %w", err)
	}
	if reply == nil {
		return nil, errors.New("desktop: X11 GetImage returned no image")
	}
	bytesPerPixel := (b.bpp + 7) / 8
	bytesPerRow := ((cw*b.bpp + b.scanlinePad - 1) / b.scanlinePad) * (b.scanlinePad / 8)
	img, err := x11ImageToRGBA(reply.Data, cw, ch, bytesPerPixel, bytesPerRow, b.redMask, b.greenMask, b.blueMask)
	if err != nil {
		return nil, fmt.Errorf("desktop: convert X11 image: %w", err)
	}
	if cw == info.Rect.Width && ch == info.Rect.Height {
		return img, nil
	}
	full := image.NewRGBA(image.Rect(0, 0, info.Rect.Width, info.Rect.Height))
	offsetX, offsetY := cx0-x0, cy0-y0
	for y := 0; y < ch; y++ {
		copy(full.Pix[(y+offsetY)*full.Stride+offsetX*4:], img.Pix[y*img.Stride:y*img.Stride+cw*4])
	}
	return full, nil
}

func (b *Bridge) Capture(ctx context.Context, req desktop.CaptureRequest) (desktop.CaptureResult, error) {
	if err := ctx.Err(); err != nil {
		return desktop.CaptureResult{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var win xproto.Window
	if strings.TrimSpace(req.WindowID) != "" {
		parsed, err := parseWindowID(req.WindowID)
		if err != nil {
			return desktop.CaptureResult{}, err
		}
		win = parsed
	} else {
		var err error
		win, err = b.activeWindowLocked()
		if err != nil {
			return desktop.CaptureResult{}, err
		}
	}
	info, err := b.windowInfoLocked(win)
	if err != nil {
		return desktop.CaptureResult{}, err
	}
	img, err := b.captureLocked(info)
	if err != nil {
		return desktop.CaptureResult{}, err
	}
	return desktop.CaptureResult{Window: info, Image: img}, nil
}

func (b *Bridge) WaitForChange(ctx context.Context, req desktop.WaitRequest) (desktop.ChangeResult, error) {
	timeout := time.Duration(req.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	deadline := time.Now().Add(timeout)
	first, err := b.Capture(ctx, desktop.CaptureRequest{WindowID: req.WindowID})
	if err != nil {
		return desktop.ChangeResult{}, err
	}
	prev := desktop.ThumbnailFromImage(first.Image)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return desktop.ChangeResult{Changed: false}, nil
		}
		wait := x11WaitPoll
		if remaining < wait {
			wait = remaining
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return desktop.ChangeResult{}, ctx.Err()
		case <-timer.C:
		}
		next, err := b.Capture(ctx, desktop.CaptureRequest{WindowID: req.WindowID})
		if err != nil {
			return desktop.ChangeResult{}, err
		}
		thumb := desktop.ThumbnailFromImage(next.Image)
		if desktop.CompareThumbnails(prev, thumb, desktop.DefaultDiffOptions()).Changed {
			return desktop.ChangeResult{Changed: true}, nil
		}
	}
}

func (b *Bridge) Execute(ctx context.Context, action desktop.Action) (desktop.ActionResult, error) {
	if err := ctx.Err(); err != nil {
		return desktop.ActionResult{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	active, err := b.activeWindowLocked()
	if err != nil {
		return desktop.ActionResult{}, err
	}
	if strings.TrimSpace(action.WindowID) != "" {
		target, err := parseWindowID(action.WindowID)
		if err != nil {
			return desktop.ActionResult{}, err
		}
		if target != active {
			return desktop.ActionResult{}, errors.New("desktop: target window is no longer active")
		}
	}
	info, err := b.windowInfoLocked(active)
	if err != nil {
		return desktop.ActionResult{}, err
	}
	switch action.Type {
	case "click":
		if err := b.clickLocked(ctx, info, action); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "click executed"}, nil
	case "type":
		if err := b.typeTextLocked(ctx, action.Text); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "text typed"}, nil
	case "press":
		if err := b.pressKeysLocked(ctx, action.Keys); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "keys pressed"}, nil
	case "scroll":
		if err := b.scrollLocked(ctx, info, action); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "scroll executed"}, nil
	case "drag":
		if err := b.dragLocked(ctx, info, action); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "drag executed"}, nil
	case "open_url":
		if err := launchDetached("xdg-open", action.Text); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "url opened"}, nil
	case "open_app":
		if action.NameLookup {
			if err := launchAppName(action.Text, action.Args); err != nil {
				return desktop.ActionResult{}, err
			}
		} else if err := launchDetached(action.Text, action.Args...); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "application opened"}, nil
	default:
		return desktop.ActionResult{}, fmt.Errorf("desktop: unsupported action type %q", action.Type)
	}
}

func launchDetached(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("desktop: launch %s: %w", name, err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func (b *Bridge) screenPoint(info desktop.WindowInfo, normX, normY int) (int, int) {
	x, y := desktop.WindowToScreen(info.Rect, normX, normY)
	return x, y
}

func (b *Bridge) fakeInput(eventType, detail byte, x, y int) {
	_ = xtest.FakeInput(b.conn, eventType, detail, uint32(xproto.TimeCurrentTime), b.root, int16(x), int16(y), 0)
}

func (b *Bridge) mouseButton(button string) (byte, error) {
	switch strings.ToLower(strings.TrimSpace(button)) {
	case "", "left":
		return 1, nil
	case "middle":
		return 2, nil
	case "right":
		return 3, nil
	default:
		return 0, fmt.Errorf("desktop: unsupported button %q", button)
	}
}

func (b *Bridge) cursorPositionLocked() (int, int, bool) {
	reply, err := xproto.QueryPointer(b.conn, b.root).Reply()
	if err != nil || reply == nil {
		return 0, 0, false
	}
	return int(reply.RootX), int(reply.RootY), true
}

// CursorPosition reports the current cursor in X11 root pixel coordinates.
func (b *Bridge) CursorPosition(ctx context.Context) (int, int, bool) {
	if ctx != nil && ctx.Err() != nil {
		return 0, 0, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cursorPositionLocked()
}

type linuxPointerDriver struct {
	b *Bridge
}

func (d linuxPointerDriver) Position() (int, int, bool) {
	return d.b.cursorPositionLocked()
}

func (d linuxPointerDriver) MoveTo(x, y int) error {
	d.b.fakeInput(xproto.MotionNotify, 0, x, y)
	d.b.conn.Sync()
	return nil
}

func (d linuxPointerDriver) DragTo(_ string, x, y int) error {
	return d.MoveTo(x, y)
}

func (d linuxPointerDriver) ButtonDown(button string, x, y int) error {
	code, err := d.b.mouseButton(button)
	if err != nil {
		return err
	}
	d.b.fakeInput(xproto.ButtonPress, code, x, y)
	d.b.conn.Sync()
	return nil
}

func (d linuxPointerDriver) ButtonUp(button string, x, y int) error {
	code, err := d.b.mouseButton(button)
	if err != nil {
		return err
	}
	d.b.fakeInput(xproto.ButtonRelease, code, x, y)
	d.b.conn.Sync()
	return nil
}

func (b *Bridge) clickLocked(ctx context.Context, info desktop.WindowInfo, action desktop.Action) error {
	button, err := b.mouseButton(action.Button)
	if err != nil {
		return err
	}
	count := action.Count
	if count == 0 {
		count = 1
	}
	if count != 1 && count != 2 {
		return fmt.Errorf("desktop: unsupported click count %d", count)
	}
	x, y := b.screenPoint(info, action.NormX, action.NormY)
	driver := linuxPointerDriver{b}
	if err := desktop.GlidePointer(ctx, driver, x, y, time.Duration(action.DurationMs)*time.Millisecond); err != nil {
		return err
	}
	for i := 0; i < count; i++ {
		if i > 0 {
			if err := sleepContext(ctx, 40*time.Millisecond); err != nil {
				return err
			}
			if err := desktop.VerifyPointer(ctx, driver, x, y); err != nil {
				return err
			}
		}
		b.fakeInput(xproto.ButtonPress, button, x, y)
		b.fakeInput(xproto.ButtonRelease, button, x, y)
	}
	b.conn.Sync()
	return nil
}

func (b *Bridge) scrollLocked(ctx context.Context, info desktop.WindowInfo, action desktop.Action) error {
	amount := action.Amount
	if amount == 0 {
		amount = 3
	}
	if amount < 1 {
		return fmt.Errorf("desktop: invalid scroll amount %d", action.Amount)
	}
	var button byte
	switch strings.ToLower(strings.TrimSpace(action.Direction)) {
	case "up":
		button = 4
	case "down":
		button = 5
	case "left":
		button = 6
	case "right":
		button = 7
	default:
		return fmt.Errorf("desktop: unsupported scroll direction %q", action.Direction)
	}
	x, y := b.screenPoint(info, action.NormX, action.NormY)
	if err := desktop.GlidePointer(ctx, linuxPointerDriver{b}, x, y, time.Duration(action.DurationMs)*time.Millisecond); err != nil {
		return err
	}
	for i := 0; i < amount; i++ {
		b.fakeInput(xproto.ButtonPress, button, x, y)
		b.fakeInput(xproto.ButtonRelease, button, x, y)
	}
	b.conn.Sync()
	return nil
}

func (b *Bridge) dragLocked(ctx context.Context, info desktop.WindowInfo, action desktop.Action) error {
	button := strings.ToLower(strings.TrimSpace(action.Button))
	if button == "" {
		button = "left"
	}
	if _, err := b.mouseButton(button); err != nil {
		return err
	}
	startX, startY := b.screenPoint(info, action.NormX, action.NormY)
	endX, endY := b.screenPoint(info, action.ToNormX, action.ToNormY)
	return desktop.DragPointer(ctx, linuxPointerDriver{b}, startX, startY, endX, endY, button, action.DurationMs, action.GlideMs)
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

var keyNameTable = map[string]xproto.Keysym{
	"ctrl":        0xffe3,
	"control":     0xffe3,
	"shift":       0xffe1,
	"alt":         0xffe9,
	"win":         0xffeb,
	"super":       0xffeb,
	"meta":        0xffeb,
	"lwin":        0xffeb,
	"rwin":        0xffec,
	"enter":       0xff0d,
	"return":      0xff0d,
	"esc":         0xff1b,
	"escape":      0xff1b,
	"tab":         0xff09,
	"space":       0x0020,
	"spacebar":    0x0020,
	"backspace":   0xff08,
	"back":        0xff08,
	"delete":      0xffff,
	"del":         0xffff,
	"insert":      0xff63,
	"ins":         0xff63,
	"home":        0xff50,
	"end":         0xff57,
	"pageup":      0xff55,
	"pgup":        0xff55,
	"pagedown":    0xff56,
	"pgdn":        0xff56,
	"up":          0xff52,
	"down":        0xff54,
	"left":        0xff51,
	"right":       0xff53,
	"capslock":    0xffe5,
	"printscreen": 0xff61,
	"f1":          0xffbe,
	"f2":          0xffbf,
	"f3":          0xffc0,
	"f4":          0xffc1,
	"f5":          0xffc2,
	"f6":          0xffc3,
	"f7":          0xffc4,
	"f8":          0xffc5,
	"f9":          0xffc6,
	"f10":         0xffc7,
	"f11":         0xffc8,
	"f12":         0xffc9,
}

func unicodeKeysym(r rune) xproto.Keysym {
	if r >= 0x20 && r <= 0x7e || r >= 0xa0 && r <= 0xff {
		return xproto.Keysym(r)
	}
	return xproto.Keysym(0x01000000 | uint32(r))
}

func (b *Bridge) ensureKeymapLocked() error {
	if len(b.keymap) > 0 {
		return nil
	}
	count := int(b.maxKeycode) - int(b.minKeycode) + 1
	if count <= 0 {
		return errors.New("desktop: invalid X11 keycode range")
	}
	reply, err := xproto.GetKeyboardMapping(b.conn, b.minKeycode, byte(count)).Reply()
	if err != nil {
		return fmt.Errorf("desktop: get keyboard mapping: %w", err)
	}
	if reply == nil {
		return errors.New("desktop: keyboard mapping unavailable")
	}
	per := int(reply.KeysymsPerKeycode)
	if per <= 0 {
		return errors.New("desktop: empty keyboard mapping")
	}
	b.keymapLen = per
	for i := 0; i < count; i++ {
		base := i * per
		if base+per > len(reply.Keysyms) {
			break
		}
		for level := 0; level < per && level < 2; level++ {
			ks := reply.Keysyms[base+level]
			if ks == 0 {
				continue
			}
			if _, exists := b.keymap[ks]; !exists {
				b.keymap[ks] = keyDef{keycode: b.minKeycode + xproto.Keycode(i), shift: level == 1}
			}
		}
		if b.spareKeycode == 0 {
			empty := true
			for level := 0; level < per; level++ {
				if reply.Keysyms[base+level] != 0 {
					empty = false
					break
				}
			}
			if empty {
				b.spareKeycode = b.minKeycode + xproto.Keycode(i)
			}
		}
	}
	return nil
}

func (b *Bridge) keyForKeysymLocked(ks xproto.Keysym) (keyDef, bool, error) {
	if def, ok := b.keymap[ks]; ok {
		return def, true, nil
	}
	if err := b.ensureKeymapLocked(); err != nil {
		return keyDef{}, false, err
	}
	if def, ok := b.keymap[ks]; ok {
		return def, true, nil
	}
	return keyDef{}, false, nil
}

func (b *Bridge) typeKeysymLocked(ctx context.Context, ks xproto.Keysym) error {
	def, mapped, err := b.keyForKeysymLocked(ks)
	if err != nil {
		return err
	}
	if mapped {
		if err := ctx.Err(); err != nil {
			return err
		}
		shiftKeycode := xproto.Keycode(0)
		if def.shift {
			if shiftDef, ok, err := b.keyForKeysymLocked(0xffe1); err != nil {
				return err
			} else if ok {
				shiftKeycode = shiftDef.keycode
			}
		}
		if shiftKeycode != 0 {
			b.fakeInput(xproto.KeyPress, byte(shiftKeycode), 0, 0)
		}
		b.fakeInput(xproto.KeyPress, byte(def.keycode), 0, 0)
		b.fakeInput(xproto.KeyRelease, byte(def.keycode), 0, 0)
		if shiftKeycode != 0 {
			b.fakeInput(xproto.KeyRelease, byte(shiftKeycode), 0, 0)
		}
		b.conn.Sync()
		return nil
	}
	if err := b.ensureKeymapLocked(); err != nil {
		return err
	}
	if b.spareKeycode == 0 {
		return errors.New("desktop: no spare X11 keycode for Unicode text input")
	}
	if b.remapKeysym != ks {
		keysyms := make([]xproto.Keysym, b.keymapLen)
		keysyms[0] = ks
		if err := xproto.ChangeKeyboardMappingChecked(b.conn, 1, b.spareKeycode, byte(b.keymapLen), keysyms).Check(); err != nil {
			return fmt.Errorf("desktop: remap keycode: %w", err)
		}
		b.conn.Sync()
		b.remapKeysym = ks
	}
	b.fakeInput(xproto.KeyPress, byte(b.spareKeycode), 0, 0)
	b.fakeInput(xproto.KeyRelease, byte(b.spareKeycode), 0, 0)
	b.conn.Sync()
	return nil
}

func (b *Bridge) clearRemapLocked() {
	if b.remapKeysym == 0 || b.spareKeycode == 0 {
		return
	}
	time.Sleep(15 * time.Millisecond)
	keysyms := make([]xproto.Keysym, b.keymapLen)
	_ = xproto.ChangeKeyboardMapping(b.conn, 1, b.spareKeycode, byte(b.keymapLen), keysyms)
	b.conn.Sync()
	b.remapKeysym = 0
}

func (b *Bridge) typeTextLocked(ctx context.Context, text string) error {
	if text == "" {
		return nil
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	defer b.clearRemapLocked()
	for _, r := range text {
		if err := ctx.Err(); err != nil {
			return err
		}
		switch r {
		case '\r', '\n':
			if err := b.pressKeysymsLocked(ctx, []xproto.Keysym{0xff0d}); err != nil {
				return err
			}
		case '\t':
			if err := b.pressKeysymsLocked(ctx, []xproto.Keysym{0xff09}); err != nil {
				return err
			}
		default:
			if err := b.typeKeysymLocked(ctx, unicodeKeysym(r)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *Bridge) lookupKeyLocked(name string) (xproto.Keysym, error) {
	normalized := strings.ToLower(strings.TrimSpace(name))
	if normalized == "" {
		return 0, errors.New("desktop: key name is empty")
	}
	if ks, ok := keyNameTable[normalized]; ok {
		return ks, nil
	}
	runes := []rune(normalized)
	if len(runes) == 1 {
		return unicodeKeysym(runes[0]), nil
	}
	return 0, fmt.Errorf("desktop: unsupported key %q", name)
}

func (b *Bridge) pressKeysymsLocked(ctx context.Context, keysyms []xproto.Keysym) error {
	if len(keysyms) == 0 {
		return errors.New("desktop: no keys provided")
	}
	if err := b.ensureKeymapLocked(); err != nil {
		return err
	}
	type resolvedKey struct {
		code  xproto.Keycode
		shift bool
	}
	resolved := make([]resolvedKey, 0, len(keysyms)+1)
	needShift := false
	for _, ks := range keysyms {
		def, ok, err := b.keyForKeysymLocked(ks)
		if err != nil {
			return err
		}
		if !ok {
			// Try a temporary remap for single-character keysyms.
			if err := b.typeKeysymLocked(ctx, ks); err != nil {
				return err
			}
			continue
		}
		resolved = append(resolved, resolvedKey{code: def.keycode, shift: def.shift})
		if def.shift {
			needShift = true
		}
	}
	if len(resolved) == 0 {
		return nil
	}
	shiftKeycode := xproto.Keycode(0)
	ksShift := xproto.Keysym(0xffe1)
	if def, ok, _ := b.keyForKeysymLocked(ksShift); ok {
		shiftKeycode = def.keycode
	}
	if needShift && shiftKeycode != 0 {
		b.fakeInput(xproto.KeyPress, byte(shiftKeycode), 0, 0)
	}
	for _, key := range resolved {
		if err := ctx.Err(); err != nil {
			if needShift && shiftKeycode != 0 {
				b.fakeInput(xproto.KeyRelease, byte(shiftKeycode), 0, 0)
				b.conn.Sync()
			}
			return err
		}
		b.fakeInput(xproto.KeyPress, byte(key.code), 0, 0)
	}
	for i := len(resolved) - 1; i >= 0; i-- {
		b.fakeInput(xproto.KeyRelease, byte(resolved[i].code), 0, 0)
	}
	if needShift && shiftKeycode != 0 {
		b.fakeInput(xproto.KeyRelease, byte(shiftKeycode), 0, 0)
	}
	b.conn.Sync()
	return nil
}

func (b *Bridge) pressKeysLocked(ctx context.Context, keys []string) error {
	if len(keys) == 0 {
		return errors.New("desktop: no keys provided")
	}
	keysyms := make([]xproto.Keysym, 0, len(keys))
	for _, name := range keys {
		ks, err := b.lookupKeyLocked(name)
		if err != nil {
			return err
		}
		keysyms = append(keysyms, ks)
	}
	return b.pressKeysymsLocked(ctx, keysyms)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
