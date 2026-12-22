//go:build linux

package linux

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSplitDesktopExecDropsFieldCodesAndQuotes(t *testing.T) {
	args, ok := splitDesktopExec(`/usr/bin/demo --title "hello world" %U %%`)
	if !ok || !reflect.DeepEqual(args, []string{"/usr/bin/demo", "--title", "hello world", "%"}) {
		t.Fatalf("unexpected exec split: %#v ok=%v", args, ok)
	}
	if _, ok := splitDesktopExec(`/usr/bin/demo "unterminated`); ok {
		t.Fatal("unterminated quote should be rejected")
	}
}

func TestFindDesktopAppMatchesExactName(t *testing.T) {
	dir := t.TempDir()
	apps := filepath.Join(dir, "applications")
	if err := os.MkdirAll(apps, 0o755); err != nil {
		t.Fatal(err)
	}
	desktop := "[Desktop Entry]\nType=Application\nName=Demo Editor\nExec=/usr/bin/demo --open %F\n"
	if err := os.WriteFile(filepath.Join(apps, "demo-editor.desktop"), []byte(desktop), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", dir)
	t.Setenv("XDG_DATA_DIRS", filepath.Join(dir, "none"))
	exe, args, ok := findDesktopApp("Demo Editor")
	if !ok || exe != "/usr/bin/demo" || !reflect.DeepEqual(args, []string{"--open"}) {
		t.Fatalf("unexpected match: %q %#v ok=%v", exe, args, ok)
	}
	if _, _, ok := findDesktopApp("Missing App"); ok {
		t.Fatal("missing app should not match")
	}
}
