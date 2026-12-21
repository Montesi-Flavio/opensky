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

func TestCropBGRA(t *testing.T) {
	// 3x2 source, one byte value per pixel repeated in its 4 channels.
	src := []byte{}
	for i := 0; i < 6; i++ {
		src = append(src, byte(i), byte(i), byte(i), byte(i))
	}
	got := cropBGRA(src, 3, 1, 1, 2, 1)
	if len(got) != 8 || got[0] != 4 || got[4] != 5 {
		t.Fatalf("cropBGRA = %v", got)
	}
	if same := cropBGRA(src, 3, 0, 0, 3, 2); &same[0] != &src[0] {
		t.Fatal("an uncropped buffer must be returned as is")
	}
}
