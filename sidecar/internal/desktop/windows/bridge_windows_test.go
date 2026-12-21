//go:build windows

package windows

import "testing"

func TestIsShellWindowClass(t *testing.T) {
	for _, class := range []string{
		"Shell_TrayWnd", "shell_secondarytraywnd", "Progman", "WorkerW",
		"TaskSwitcherWnd", "TaskSwitcherOverlayWnd", "TaskListOverlayWnd",
		"ForegroundStaging", "MultitaskingViewFrame",
		"XamlExplorerHostIslandWindow", "#32771",
	} {
		if !isShellWindowClass(class) {
			t.Errorf("isShellWindowClass(%q) = false, want true", class)
		}
	}
	for _, class := range []string{"Chrome_WidgetWin_1", "Notepad", "ApplicationFrameWindow", ""} {
		if isShellWindowClass(class) {
			t.Errorf("isShellWindowClass(%q) = true, want false", class)
		}
	}
}

func TestHasCaptureContent(t *testing.T) {
	if hasCaptureContent(nil) {
		t.Error("nil buffer has content")
	}
	if hasCaptureContent([]byte{0, 0, 0, 0, 0, 0, 0, 0}) {
		t.Error("all-black buffer has content")
	}
	if !hasCaptureContent([]byte{0, 0, 0, 0, 0, 0, 1, 0}) {
		t.Error("non-black pixel was not detected")
	}
}
