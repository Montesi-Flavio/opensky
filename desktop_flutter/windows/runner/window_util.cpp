#include "window_util.h"

#include <flutter_windows.h>

double ScaleFor(HWND hwnd) {
  return FlutterDesktopGetDpiForHWND(hwnd) / 96.0;
}

void ForceForeground(HWND hwnd) {
  HWND foreground = GetForegroundWindow();
  if (foreground == hwnd) {
    return;
  }
  DWORD foreground_thread = GetWindowThreadProcessId(foreground, nullptr);
  DWORD current_thread = GetCurrentThreadId();
  if (foreground && foreground_thread != current_thread) {
    AttachThreadInput(foreground_thread, current_thread, TRUE);
    BringWindowToTop(hwnd);
    SetForegroundWindow(hwnd);
    AttachThreadInput(foreground_thread, current_thread, FALSE);
  } else {
    BringWindowToTop(hwnd);
    SetForegroundWindow(hwnd);
  }
}

void ApplyDisplayAffinity(HWND hwnd, bool protect) {
  if (hwnd) {
    SetWindowDisplayAffinity(hwnd, protect ? WDA_EXCLUDEFROMCAPTURE : WDA_NONE);
  }
}
