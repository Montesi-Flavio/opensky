//go:build darwin && cgo

package macos

/*
#cgo darwin LDFLAGS: -framework CoreGraphics -framework CoreFoundation
#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CoreFoundation.h>
#include <stdint.h>
#include <string.h>

typedef struct {
	uint32_t window_id;
	int32_t pid;
	double x;
	double y;
	double width;
	double height;
	char title[512];
	char owner[256];
} mac_list_window;

static void mac_copy_cfstr(CFStringRef str, char *dst, size_t dstSize) {
	if (dstSize == 0) return;
	dst[0] = '\0';
	if (str) CFStringGetCString(str, dst, (CFIndex)dstSize, kCFStringEncodingUTF8);
}

static int mac_list_windows(int32_t exclude_pid, mac_list_window *out, int max) {
	if (!out || max <= 0) return 0;
	CFArrayRef windows = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID);
	if (!windows) return 0;
	int count = 0;
	CFIndex total = CFArrayGetCount(windows);
	for (CFIndex i = 0; i < total && count < max; i++) {
		CFDictionaryRef dict = (CFDictionaryRef)CFArrayGetValueAtIndex(windows, i);
		if (!dict) continue;
		CFNumberRef layerNum = (CFNumberRef)CFDictionaryGetValue(dict, kCGWindowLayer);
		int32_t layer = 0;
		if (layerNum) CFNumberGetValue(layerNum, kCGNumberSInt32Type, &layer);
		if (layer != 0) continue;
		CFNumberRef wid = (CFNumberRef)CFDictionaryGetValue(dict, kCGWindowNumber);
		CFNumberRef pid = (CFNumberRef)CFDictionaryGetValue(dict, kCGWindowOwnerPID);
		if (!wid || !pid) continue;
		uint32_t window_id = 0;
		int32_t pid_value = 0;
		if (!CFNumberGetValue(wid, kCGNumberSInt32Type, &window_id)) continue;
		if (!CFNumberGetValue(pid, kCGNumberSInt32Type, &pid_value)) continue;
		if (exclude_pid != 0 && pid_value == exclude_pid) continue;
		CFDictionaryRef bounds = (CFDictionaryRef)CFDictionaryGetValue(dict, kCGWindowBounds);
		if (!bounds) continue;
		CGRect rect;
		if (!CGRectMakeWithDictionaryRepresentation(bounds, &rect)) continue;
		if (rect.size.width < 64 || rect.size.height < 40) continue;
		CFStringRef title = (CFStringRef)CFDictionaryGetValue(dict, kCGWindowName);
		CFStringRef owner = (CFStringRef)CFDictionaryGetValue(dict, kCGWindowOwnerName);
		char title_buf[512];
		char owner_buf[256];
		mac_copy_cfstr(title, title_buf, sizeof(title_buf));
		mac_copy_cfstr(owner, owner_buf, sizeof(owner_buf));
		if (title_buf[0] == '\0') continue;
		mac_list_window *dst = &out[count++];
		memset(dst, 0, sizeof(*dst));
		dst->window_id = window_id;
		dst->pid = pid_value;
		dst->x = rect.origin.x;
		dst->y = rect.origin.y;
		dst->width = rect.size.width;
		dst->height = rect.size.height;
		strncpy(dst->title, title_buf, sizeof(dst->title) - 1);
		strncpy(dst->owner, owner_buf, sizeof(dst->owner) - 1);
	}
	CFRelease(windows);
	return count;
}
*/
import "C"

import (
	"context"
	"math"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

// ListWindows enumerates visible top-level application windows in front-to-back order.
func (b *Bridge) ListWindows(ctx context.Context) ([]desktop.WindowInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	arr := make([]C.mac_list_window, 50)
	count := C.mac_list_windows(C.int32_t(b.ownPID), &arr[0], C.int(len(arr)))
	if count <= 0 {
		return nil, nil
	}
	out := make([]desktop.WindowInfo, 0, int(count))
	for i := 0; i < int(count); i++ {
		w := arr[i]
		out = append(out, desktop.WindowInfo{
			ID:          formatWindowID(uint32(w.window_id)),
			Title:       C.GoString(&w.title[0]),
			ProcessID:   uint32(w.pid),
			ProcessName: C.GoString(&w.owner[0]),
			Rect: desktop.Rect{
				X:      int(math.Round(float64(w.x))),
				Y:      int(math.Round(float64(w.y))),
				Width:  int(math.Round(float64(w.width))),
				Height: int(math.Round(float64(w.height))),
			},
			DPIScale: 1,
		})
	}
	return out, nil
}
