//go:build darwin && cgo

package macos

/*
#cgo darwin LDFLAGS: -framework ApplicationServices -framework CoreFoundation -framework CoreGraphics
#include <ApplicationServices/ApplicationServices.h>
#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CoreFoundation.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

#define MAC_AX_ELEMENT_MAX 300

typedef struct {
	char role[64];
	char subrole[64];
	char name[256];
	char value[256];
	char description[256];
	char identifier[128];
	char layer[32];
	double x;
	double y;
	double w;
	double h;
	int enabled;
	int focused;
	int sensitive;
} mac_ax_element;

typedef struct {
	int count;
	mac_ax_element items[MAC_AX_ELEMENT_MAX];
} mac_ax_list;

static void mac_ax_str(CFTypeRef value, char *dst, size_t dstSize) {
	if (!dst || dstSize == 0) return;
	dst[0] = '\0';
	if (!value || CFGetTypeID(value) != CFStringGetTypeID()) return;
	CFStringGetCString((CFStringRef)value, dst, (CFIndex)dstSize, kCFStringEncodingUTF8);
}

static CFTypeRef mac_ax_attr(AXUIElementRef elem, CFStringRef attr) {
	CFTypeRef value = NULL;
	if (AXUIElementCopyAttributeValue(elem, attr, &value) != kAXErrorSuccess) return NULL;
	return value;
}

static int mac_ax_bool(AXUIElementRef elem, CFStringRef attr, int fallback) {
	CFTypeRef value = mac_ax_attr(elem, attr);
	if (!value) return fallback;
	int out = fallback;
	if (CFGetTypeID(value) == CFBooleanGetTypeID()) out = CFBooleanGetValue((CFBooleanRef)value) ? 1 : 0;
	CFRelease(value);
	return out;
}

typedef struct {
	AXUIElementRef elem;
	int depth;
	const char *layer;
} mac_ax_frame;

static void mac_ax_walk(mac_ax_frame *frame, int *visited, mac_ax_list *out, int limit) {
	if (!frame || !frame->elem || *visited >= 800 || frame->depth > 8 || out->count >= limit) return;
	(*visited)++;

	AXUIElementRef elem = frame->elem;
	CFTypeRef role_ref = mac_ax_attr(elem, kAXRoleAttribute);
	CFTypeRef subrole_ref = mac_ax_attr(elem, kAXSubroleAttribute);
	char role[64] = {0};
	char subrole[64] = {0};
	mac_ax_str(role_ref, role, sizeof(role));
	mac_ax_str(subrole_ref, subrole, sizeof(subrole));
	if (role_ref) CFRelease(role_ref);
	if (subrole_ref) CFRelease(subrole_ref);
	if (role[0] == '\0') return;

	const char *layer = frame->layer ? frame->layer : "";
	if (strcmp(role, "AXMenu") == 0) layer = "menu";
	else if (strcmp(role, "AXPopover") == 0) layer = "popover";
	else if (strcmp(role, "AXSheet") == 0) layer = "sheet";
	else if (strcmp(role, "AXWindow") == 0 && strcmp(subrole, "AXDialog") == 0) layer = "dialog";

	int skip = strcmp(role, "AXApplication") == 0 || strcmp(role, "AXWindow") == 0;
	if (!skip && out->count < limit) {
		mac_ax_element *dst = &out->items[out->count];
		memset(dst, 0, sizeof(*dst));
		strncpy(dst->role, role, sizeof(dst->role) - 1);
		strncpy(dst->subrole, subrole, sizeof(dst->subrole) - 1);
		strncpy(dst->layer, layer, sizeof(dst->layer) - 1);
		CFTypeRef v = mac_ax_attr(elem, kAXTitleAttribute);
		mac_ax_str(v, dst->name, sizeof(dst->name));
		if (v) CFRelease(v);
		if (dst->name[0] == '\0') {
			v = mac_ax_attr(elem, kAXDescriptionAttribute);
			mac_ax_str(v, dst->name, sizeof(dst->name));
			if (v) CFRelease(v);
		}
		v = mac_ax_attr(elem, kAXDescriptionAttribute);
		mac_ax_str(v, dst->description, sizeof(dst->description));
		if (v) CFRelease(v);
		v = mac_ax_attr(elem, kAXIdentifierAttribute);
		mac_ax_str(v, dst->identifier, sizeof(dst->identifier));
		if (v) CFRelease(v);
		if (strcmp(subrole, "AXSecureTextField") == 0) {
			dst->sensitive = 1;
		} else {
			v = mac_ax_attr(elem, kAXValueAttribute);
			mac_ax_str(v, dst->value, sizeof(dst->value));
			if (v) CFRelease(v);
		}
		dst->enabled = mac_ax_bool(elem, kAXEnabledAttribute, 1);
		dst->focused = mac_ax_bool(elem, kAXFocusedAttribute, 0);
		CFTypeRef pos = mac_ax_attr(elem, kAXPositionAttribute);
		CFTypeRef size = mac_ax_attr(elem, kAXSizeAttribute);
		CGPoint point = {0, 0};
		CGSize cg_size = {0, 0};
		if (pos && AXValueGetValue((AXValueRef)pos, kAXValueCGPointType, &point)) {
			dst->x = point.x;
			dst->y = point.y;
		}
		if (size && AXValueGetValue((AXValueRef)size, kAXValueCGSizeType, &cg_size)) {
			dst->w = cg_size.width;
			dst->h = cg_size.height;
		}
		if (pos) CFRelease(pos);
		if (size) CFRelease(size);
		if (dst->w > 0 && dst->h > 0) out->count++;
	}

	CFTypeRef children_ref = mac_ax_attr(elem, kAXChildrenAttribute);
	if (children_ref && CFGetTypeID(children_ref) == CFArrayGetTypeID()) {
		CFArrayRef children = (CFArrayRef)children_ref;
		CFIndex count = CFArrayGetCount(children);
		for (CFIndex i = 0; i < count && *visited < 800 && out->count < limit; i++) {
			AXUIElementRef child = (AXUIElementRef)CFArrayGetValueAtIndex(children, i);
			if (!child) continue;
			mac_ax_frame next = {child, frame->depth + 1, layer};
			mac_ax_walk(&next, visited, out, limit);
		}
	}
	if (children_ref) CFRelease(children_ref);
}

static mac_ax_list *mac_ax_copy(pid_t pid, const char *window_title, int limit) {
	if (limit <= 0) return NULL;
	if (limit > MAC_AX_ELEMENT_MAX) limit = MAC_AX_ELEMENT_MAX;
	if (!AXIsProcessTrusted()) return NULL;
	mac_ax_list *out = calloc(1, sizeof(mac_ax_list));
	if (!out) return NULL;
	AXUIElementRef app = AXUIElementCreateApplication(pid);
	if (!app) return out;

	AXUIElementRef window = NULL;
	CFTypeRef focused = mac_ax_attr(app, kAXFocusedWindowAttribute);
	if (focused && CFGetTypeID(focused) == AXUIElementGetTypeID()) {
		window = (AXUIElementRef)focused;
		CFRetain(window);
	}
	if (focused) CFRelease(focused);

	if (!window && window_title && window_title[0] != '\0') {
		CFTypeRef windows_ref = mac_ax_attr(app, kAXWindowsAttribute);
		if (windows_ref && CFGetTypeID(windows_ref) == CFArrayGetTypeID()) {
			CFArrayRef windows = (CFArrayRef)windows_ref;
			CFIndex total = CFArrayGetCount(windows);
			for (CFIndex i = 0; i < total; i++) {
				AXUIElementRef win = (AXUIElementRef)CFArrayGetValueAtIndex(windows, i);
				if (!win) continue;
				CFTypeRef title_ref = mac_ax_attr(win, kAXTitleAttribute);
				char title[512] = {0};
				mac_ax_str(title_ref, title, sizeof(title));
				if (title_ref) CFRelease(title_ref);
				if (strcmp(title, window_title) == 0) {
					window = win;
					CFRetain(window);
					break;
				}
			}
		}
		if (windows_ref) CFRelease(windows_ref);
	}
	if (!window) {
		CFTypeRef main_win = mac_ax_attr(app, kAXMainWindowAttribute);
		if (main_win && CFGetTypeID(main_win) == AXUIElementGetTypeID()) {
			window = (AXUIElementRef)main_win;
			CFRetain(window);
		}
		if (main_win) CFRelease(main_win);
	}
	if (!window) {
		CFTypeRef windows_ref = mac_ax_attr(app, kAXWindowsAttribute);
		if (windows_ref && CFGetTypeID(windows_ref) == CFArrayGetTypeID() && CFArrayGetCount((CFArrayRef)windows_ref) > 0) {
			window = (AXUIElementRef)CFArrayGetValueAtIndex((CFArrayRef)windows_ref, 0);
			CFRetain(window);
		}
		if (windows_ref) CFRelease(windows_ref);
	}
	if (window) {
		int visited = 0;
		mac_ax_frame frame = {window, 0, ""};
		mac_ax_walk(&frame, &visited, out, limit);
		CFRelease(window);
	}
	CFRelease(app);
	return out;
}

static void mac_ax_free(mac_ax_list *list) {
	if (list) free(list);
}
*/
import "C"

import (
	"context"
	"math"
	"strings"
	"unsafe"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

// ListElements implements desktop.ElementInspector using the macOS
// Accessibility API for the active window's application.
func (b *Bridge) ListElements(ctx context.Context, window desktop.WindowInfo, limit int) ([]desktop.Element, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if window.ProcessID == 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 150 {
		limit = 150
	}
	title := C.CString(window.Title)
	defer C.free(unsafe.Pointer(title))
	list := C.mac_ax_copy(C.pid_t(window.ProcessID), title, C.int(limit))
	if list == nil {
		return nil, nil
	}
	defer C.mac_ax_free(list)
	count := int(list.count)
	elements := make([]desktop.Element, 0, count)
	for i := 0; i < count; i++ {
		item := list.items[i]
		subrole := C.GoString(&item.subrole[0])
		role := normalizeAXRole(C.GoString(&item.role[0]), subrole)
		if role == "" {
			continue
		}
		elements = append(elements, desktop.Element{
			Role:        role,
			Name:        strings.TrimSpace(C.GoString(&item.name[0])),
			Value:       strings.TrimSpace(C.GoString(&item.value[0])),
			Description: strings.TrimSpace(C.GoString(&item.description[0])),
			Identifier:  strings.TrimSpace(C.GoString(&item.identifier[0])),
			Rect: desktop.Rect{
				X:      int(math.Round(float64(item.x))),
				Y:      int(math.Round(float64(item.y))),
				Width:  int(math.Round(float64(item.w))),
				Height: int(math.Round(float64(item.h))),
			},
			Enabled:   item.enabled != 0,
			Focused:   item.focused != 0,
			Layer:     strings.TrimSpace(C.GoString(&item.layer[0])),
			Sensitive: item.sensitive != 0,
			Source:    "ax",
		})
	}
	return elements, nil
}

func normalizeAXRole(role, subrole string) string {
	role = strings.TrimPrefix(strings.TrimSpace(role), "AX")
	switch role {
	case "Button":
		return "button"
	case "CheckBox":
		return "checkbox"
	case "RadioButton":
		return "radiobutton"
	case "MenuItem":
		return "menuitem"
	case "MenuButton":
		return "menubutton"
	case "PopUpButton":
		return "popupbutton"
	case "Link":
		return "link"
	case "TextField", "SecureTextField":
		return "textfield"
	case "TextArea":
		return "textarea"
	case "SearchField":
		return "searchfield"
	case "ComboBox":
		return "combobox"
	case "Cell":
		return "cell"
	case "Row":
		return "row"
	case "Slider":
		return "slider"
	case "Tab":
		return "tab"
	case "StaticText":
		return "text"
	case "Image":
		return "image"
	case "Group":
		return "group"
	case "DisclosureTriangle":
		return "disclosure"
	}
	if subrole == "AXSecureTextField" {
		return "textfield"
	}
	if role == "" {
		return ""
	}
	return strings.ToLower(role)
}
