package tools

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func writeTestFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExecutableStem(t *testing.T) {
	cases := map[string]string{
		`C:\Users\a\Downloads\rustdesk.exe`: "rustdesk",
		"Rust Desk":                         "rustdesk",
		"RustDesk.EXE":                      "rustdesk",
		"rustdesk-1.4.4-x86_64.exe":         "rustdesk144x8664",
		"":                                  "",
	}
	for in, want := range cases {
		if got := executableStem(in); got != want {
			t.Errorf("executableStem(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFindExecutablesInSubfolders(t *testing.T) {
	downloads := t.TempDir()
	programs := t.TempDir()
	writeTestFile(t, filepath.Join(downloads, "rustdesk-1.4.4-x86_64.exe"))
	writeTestFile(t, filepath.Join(downloads, "tools", "remote", "RustDesk.exe"))
	writeTestFile(t, filepath.Join(downloads, "tools", "remote", "rustdesk.txt"))
	writeTestFile(t, filepath.Join(downloads, "a", "b", "c", "rustdesk.exe")) // deeper than the search depth
	writeTestFile(t, filepath.Join(programs, "RustDesk", "unins000.exe"))
	writeTestFile(t, filepath.Join(programs, "RustDesk", "myrustdeskhelper.exe"))
	writeTestFile(t, filepath.Join(programs, "Other", "other.exe"))

	got := findExecutables(context.Background(), "rustdesk", []string{downloads, programs, downloads}, ".exe", 5)
	want := []string{
		filepath.Join(downloads, "tools", "remote", "RustDesk.exe"),
		filepath.Join(downloads, "rustdesk-1.4.4-x86_64.exe"),
		filepath.Join(programs, "RustDesk", "myrustdeskhelper.exe"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("findExecutables = %v, want %v", got, want)
	}

	if got := findExecutables(context.Background(), "rustdesk", []string{downloads}, ".exe", 1); len(got) != 1 {
		t.Fatalf("limit 1 returned %v", got)
	}
	if got := findExecutables(context.Background(), "r", []string{downloads}, ".exe", 5); got != nil {
		t.Fatalf("one-letter stem returned %v", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := findExecutables(ctx, "rustdesk", []string{downloads}, ".exe", 5); len(got) != 0 {
		t.Fatalf("cancelled search returned %v", got)
	}
}

func TestNearestSearchableDir(t *testing.T) {
	root := t.TempDir()
	downloads := filepath.Join(root, "Downloads")
	if err := os.MkdirAll(downloads, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := nearestSearchableDir(filepath.Join(downloads, "rustdesk.exe")); got != downloads {
		t.Fatalf("missing file: got %q, want %q", got, downloads)
	}
	if got := nearestSearchableDir(filepath.Join(downloads, "missing", "rustdesk.exe")); got != "" {
		t.Fatalf("missing parent must not climb further, got %q", got)
	}
	if got := nearestSearchableDir(downloads); got != downloads {
		t.Fatalf("folder: got %q, want %q", got, downloads)
	}
	if got := nearestSearchableDir("rustdesk"); got != "" {
		t.Fatalf("relative name: got %q", got)
	}
	volumeRoot := filepath.VolumeName(root) + string(filepath.Separator)
	if got := nearestSearchableDir(filepath.Join(volumeRoot, "x.exe")); got != "" {
		t.Fatalf("drive root must not be searched, got %q", got)
	}
}
