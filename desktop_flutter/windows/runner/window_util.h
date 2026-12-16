#ifndef RUNNER_WINDOW_UTIL_H_
#define RUNNER_WINDOW_UTIL_H_

#include <windows.h>

// Display scale of |hwnd| (1.0 = 96 DPI). Works for windows of any process.
double ScaleFor(HWND hwnd);

// Brings |hwnd| to the foreground even when another process owns the
// current foreground window.
void ForceForeground(HWND hwnd);

// Hides |hwnd| from screen capture (WDA_EXCLUDEFROMCAPTURE) when |protect|.
// Only the process that owns the window may call this.
void ApplyDisplayAffinity(HWND hwnd, bool protect);

#endif  // RUNNER_WINDOW_UTIL_H_
