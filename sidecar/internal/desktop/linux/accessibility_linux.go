//go:build linux

package linux

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

const (
	atspiA11yBusDest     = "org.a11y.Bus"
	atspiA11yBusPath     = "/org/a11y/bus"
	atspiStatusIfc       = "org.a11y.Status"
	atspiRegistryDest    = "org.a11y.atspi.Registry"
	atspiRootPath        = dbus.ObjectPath("/org/a11y/atspi/accessible/root")
	atspiAccessibleIfc   = "org.a11y.atspi.Accessible"
	atspiComponentIfc    = "org.a11y.atspi.Component"
	atspiTextIfc         = "org.a11y.atspi.Text"
	atspiPropertiesGet   = "org.freedesktop.DBus.Properties.Get"
	atspiCallTimeout     = 350 * time.Millisecond
	atspiCoordScreen     = uint32(0)
	atspiStateEditable   = 7
	atspiStateEnabled    = 8
	atspiStateFocused    = 12
	atspiStateMultiLine  = 17
	atspiStateSensitive  = 24
	atspiStateShowing    = 25
	atspiStateSingleLine = 26
)

type atspiRef struct {
	Name string
	Path dbus.ObjectPath
}

type atspiExtents struct {
	X int32
	Y int32
	W int32
	H int32
}

// ListElements implements desktop.ElementInspector using AT-SPI2 over D-Bus.
func (b *Bridge) ListElements(ctx context.Context, window desktop.WindowInfo, limit int) ([]desktop.Element, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 150 {
		limit = 150
	}
	b.atspiMu.Lock()
	defer b.atspiMu.Unlock()
	conn, err := b.atspiConnLocked(ctx)
	if err != nil {
		return nil, err
	}
	root := atspiRef{Name: atspiRegistryDest, Path: atspiRootPath}
	frame, ok := findATSPIFrame(ctx, conn, root, window)
	if !ok {
		return nil, nil
	}
	out := make([]desktop.Element, 0, minATSPI(limit, 32))
	visited := 0
	walkATSPI(ctx, conn, frame, window, "", 0, &visited, limit, &out)
	return out, nil
}

func (b *Bridge) atspiConnLocked(ctx context.Context) (*dbus.Conn, error) {
	if b.atspiConn != nil && b.atspiConn.Connected() {
		return b.atspiConn, nil
	}
	session, err := dbus.SessionBus()
	if err != nil {
		return nil, fmt.Errorf("atspi: session bus: %w", err)
	}
	_ = enableATSPIStatus(session)
	var addr string
	callCtx, cancel := context.WithTimeout(ctx, atspiCallTimeout)
	defer cancel()
	if err := session.Object(atspiA11yBusDest, dbus.ObjectPath(atspiA11yBusPath)).
		CallWithContext(callCtx, atspiA11yBusDest+".GetAddress", 0).Store(&addr); err != nil {
		// Some distributions expose AT-SPI directly on the session bus.
		b.atspiConn = session
		return session, nil
	}
	conn, err := dbus.Connect(addr)
	if err != nil {
		return nil, fmt.Errorf("atspi: connect accessibility bus: %w", err)
	}
	b.atspiConn = conn
	return conn, nil
}

func enableATSPIStatus(session *dbus.Conn) error {
	obj := session.Object(atspiA11yBusDest, dbus.ObjectPath(atspiA11yBusPath))
	var variant dbus.Variant
	ctx, cancel := context.WithTimeout(context.Background(), atspiCallTimeout)
	defer cancel()
	if err := obj.CallWithContext(ctx, atspiPropertiesGet, 0, atspiStatusIfc, "IsEnabled").Store(&variant); err == nil {
		if enabled, ok := variant.Value().(bool); ok && enabled {
			return nil
		}
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), atspiCallTimeout)
	defer cancel2()
	return obj.CallWithContext(ctx2, "org.freedesktop.DBus.Properties.Set", 0,
		atspiStatusIfc, "IsEnabled", dbus.MakeVariant(true)).Err
}

func findATSPIFrame(ctx context.Context, conn *dbus.Conn, root atspiRef, window desktop.WindowInfo) (atspiRef, bool) {
	apps := atspiChildren(ctx, conn, root)
	var best atspiRef
	bestScore := 0
	for _, app := range apps {
		children := atspiChildren(ctx, conn, app)
		for _, child := range children {
			role := strings.ToLower(atspiRoleName(ctx, conn, child))
			if role != "frame" && role != "window" && role != "dialog" && role != "alert" {
				continue
			}
			score := atspiFrameScore(ctx, conn, app, child, role, window)
			if score > bestScore {
				bestScore = score
				best = child
			}
		}
	}
	return best, bestScore > 0
}

func atspiFrameScore(ctx context.Context, conn *dbus.Conn, app, frame atspiRef, role string, window desktop.WindowInfo) int {
	score := 0
	matched := false
	name := atspiPropertyString(ctx, conn, frame, "Name")
	if title := strings.TrimSpace(window.Title); title != "" && name != "" {
		if strings.EqualFold(name, title) {
			score += 20
			matched = true
		} else if strings.Contains(strings.ToLower(name), strings.ToLower(title)) || strings.Contains(strings.ToLower(title), strings.ToLower(name)) {
			score += 8
			matched = true
		}
	}
	appName := atspiPropertyString(ctx, conn, app, "Name")
	if proc := strings.TrimSpace(window.ProcessName); proc != "" && appName != "" {
		if strings.EqualFold(appName, proc) || strings.Contains(strings.ToLower(appName), strings.ToLower(proc)) {
			score += 8
			matched = true
		}
	}
	if ext, ok := atspiExtentsOf(ctx, conn, frame); ok && window.Rect.Width > 0 && window.Rect.Height > 0 {
		if absInt(ext.X-int32(window.Rect.X)) <= 16 && absInt(ext.Y-int32(window.Rect.Y)) <= 16 &&
			absInt(ext.W-int32(window.Rect.Width)) <= 32 && absInt(ext.H-int32(window.Rect.Height)) <= 32 {
			score += 10
			matched = true
		}
	}
	if !matched {
		// Never attach an unrelated toolkit's active frame to a window with no
		// accessibility tree (for example a Tk window next to a GTK app).
		return 0
	}
	states := atspiStates(ctx, conn, frame)
	if atspiState(states, 1) { // ACTIVE
		score += 5
	}
	if role == "frame" || role == "window" {
		score += 1
	}
	return score
}

func walkATSPI(ctx context.Context, conn *dbus.Conn, ref atspiRef, window desktop.WindowInfo, layer string, depth int, visited *int, limit int, out *[]desktop.Element) {
	if depth > 8 || *visited >= 900 || len(*out) >= limit || ctx.Err() != nil {
		return
	}
	*visited++
	roleName := strings.ToLower(atspiRoleName(ctx, conn, ref))
	states := atspiStates(ctx, conn, ref)
	if roleName == "dialog" || roleName == "alert" {
		layer = "dialog"
	} else if roleName == "menu" || roleName == "popup menu" {
		layer = "menu"
	}
	enabled := atspiState(states, atspiStateEnabled) || atspiState(states, atspiStateSensitive)
	if atspiState(states, atspiStateShowing) {
		role := atspiElementRole(roleName, states)
		if role != "" {
			if ext, ok := atspiExtentsOf(ctx, conn, ref); ok {
				rect := desktop.Rect{X: int(ext.X), Y: int(ext.Y), Width: int(ext.W), Height: int(ext.H)}
				if window.Rect.Width > 0 && window.Rect.Height > 0 {
					rect = clampATSPIRect(rect, window.Rect)
				}
				if rect.Width > 0 && rect.Height > 0 {
					sensitive := strings.Contains(roleName, "password") || strings.Contains(roleName, "secure")
					el := desktop.Element{
						Role:        role,
						Name:        strings.TrimSpace(atspiPropertyString(ctx, conn, ref, "Name")),
						Description: strings.TrimSpace(atspiPropertyString(ctx, conn, ref, "Description")),
						Identifier:  strings.TrimSpace(atspiPropertyString(ctx, conn, ref, "AccessibleId")),
						Rect:        rect,
						Enabled:     enabled,
						Focused:     atspiState(states, atspiStateFocused),
						Layer:       layer,
						Sensitive:   sensitive,
						Source:      "atspi",
					}
					if !sensitive && (roleName == "entry" || roleName == "spin button" || (roleName == "text" && atspiState(states, atspiStateEditable))) {
						el.Value = strings.TrimSpace(atspiText(ctx, conn, ref))
					}
					*out = append(*out, el)
				}
			}
		}
	}
	if len(*out) >= limit || *visited >= 900 {
		return
	}
	for _, child := range atspiChildren(ctx, conn, ref) {
		walkATSPI(ctx, conn, child, window, layer, depth+1, visited, limit, out)
		if len(*out) >= limit || *visited >= 900 {
			return
		}
	}
}

func atspiChildren(ctx context.Context, conn *dbus.Conn, ref atspiRef) []atspiRef {
	callCtx, cancel := context.WithTimeout(ctx, atspiCallTimeout)
	defer cancel()
	var kids []atspiRef
	obj := conn.Object(ref.Name, ref.Path)
	if err := obj.CallWithContext(callCtx, atspiAccessibleIfc+".GetChildren", 0).Store(&kids); err == nil {
		return kids
	}
	var countVar dbus.Variant
	countCtx, cancelCount := context.WithTimeout(ctx, atspiCallTimeout)
	defer cancelCount()
	if err := obj.CallWithContext(countCtx, atspiPropertiesGet, 0, atspiAccessibleIfc, "ChildCount").Store(&countVar); err != nil {
		return nil
	}
	count, _ := countVar.Value().(int32)
	if count <= 0 {
		return nil
	}
	if count > 500 {
		count = 500
	}
	kids = make([]atspiRef, 0, count)
	for i := int32(0); i < count; i++ {
		childCtx, childCancel := context.WithTimeout(ctx, atspiCallTimeout)
		var child atspiRef
		err := obj.CallWithContext(childCtx, atspiAccessibleIfc+".GetChildAtIndex", 0, i).Store(&child)
		childCancel()
		if err == nil {
			kids = append(kids, child)
		}
	}
	return kids
}

func atspiRoleName(ctx context.Context, conn *dbus.Conn, ref atspiRef) string {
	callCtx, cancel := context.WithTimeout(ctx, atspiCallTimeout)
	defer cancel()
	var role string
	if err := conn.Object(ref.Name, ref.Path).
		CallWithContext(callCtx, atspiAccessibleIfc+".GetRoleName", 0).Store(&role); err == nil {
		return role
	}
	return ""
}

func atspiPropertyString(ctx context.Context, conn *dbus.Conn, ref atspiRef, property string) string {
	callCtx, cancel := context.WithTimeout(ctx, atspiCallTimeout)
	defer cancel()
	var variant dbus.Variant
	if err := conn.Object(ref.Name, ref.Path).
		CallWithContext(callCtx, atspiPropertiesGet, 0, atspiAccessibleIfc, property).Store(&variant); err != nil {
		return ""
	}
	text, _ := variant.Value().(string)
	return text
}

func atspiStates(ctx context.Context, conn *dbus.Conn, ref atspiRef) []uint32 {
	callCtx, cancel := context.WithTimeout(ctx, atspiCallTimeout)
	defer cancel()
	var states []uint32
	if err := conn.Object(ref.Name, ref.Path).
		CallWithContext(callCtx, atspiAccessibleIfc+".GetState", 0).Store(&states); err != nil {
		return nil
	}
	return states
}

func atspiExtentsOf(ctx context.Context, conn *dbus.Conn, ref atspiRef) (atspiExtents, bool) {
	callCtx, cancel := context.WithTimeout(ctx, atspiCallTimeout)
	defer cancel()
	var ext atspiExtents
	if err := conn.Object(ref.Name, ref.Path).
		CallWithContext(callCtx, atspiComponentIfc+".GetExtents", 0, atspiCoordScreen).Store(&ext); err != nil {
		return atspiExtents{}, false
	}
	if ext.W <= 0 || ext.H <= 0 {
		return atspiExtents{}, false
	}
	return ext, true
}

func atspiText(ctx context.Context, conn *dbus.Conn, ref atspiRef) string {
	callCtx, cancel := context.WithTimeout(ctx, atspiCallTimeout)
	defer cancel()
	var text string
	if err := conn.Object(ref.Name, ref.Path).
		CallWithContext(callCtx, atspiTextIfc+".GetText", 0, int32(0), int32(-1)).Store(&text); err != nil {
		return ""
	}
	return text
}

func atspiState(states []uint32, bit uint) bool {
	word := bit / 32
	if int(word) >= len(states) {
		return false
	}
	return states[word]&(1<<(bit%32)) != 0
}

func atspiElementRole(role string, states []uint32) string {
	switch role {
	case "push button", "toggle button", "push button menu", "button":
		return "button"
	case "check box", "checkbox":
		return "checkbox"
	case "radio button", "radiobutton":
		return "radiobutton"
	case "menu item", "check menu item", "radio menu item", "menuitem":
		return "menuitem"
	case "link":
		return "link"
	case "entry", "password text", "passwordtext", "textfield":
		return "textfield"
	case "text", "textarea":
		if role == "textarea" {
			return "textarea"
		}
		if atspiState(states, atspiStateEditable) {
			// GTK3 exposes GtkEntry as role "text" with EDITABLE. Use the
			// SINGLE_LINE/MULTI_LINE states to distinguish fields from text areas.
			if atspiState(states, atspiStateMultiLine) && !atspiState(states, atspiStateSingleLine) {
				return "textarea"
			}
			return "textfield"
		}
		return ""
	case "combo box", "combobox":
		return "combobox"
	case "page tab", "tab", "pagetab":
		return "tab"
	case "list item", "listitem":
		return "listitem"
	case "tree item", "treeitem":
		return "treeitem"
	case "slider":
		return "slider"
	case "spin button", "spinbutton":
		return "spinbutton"
	case "table cell", "tablecell", "cell":
		return "cell"
	case "menu":
		return ""
	default:
		return ""
	}
}

func clampATSPIRect(rect, bounds desktop.Rect) desktop.Rect {
	x0 := maxATSPI(rect.X, bounds.X)
	y0 := maxATSPI(rect.Y, bounds.Y)
	x1 := minATSPI(rect.X+rect.Width, bounds.X+bounds.Width)
	y1 := minATSPI(rect.Y+rect.Height, bounds.Y+bounds.Height)
	if x1 <= x0 || y1 <= y0 {
		return desktop.Rect{}
	}
	return desktop.Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
}

func maxATSPI(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minATSPI(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func absInt(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}
