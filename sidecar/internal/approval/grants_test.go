package approval

import (
	"path/filepath"
	"testing"
)

func TestGrantStorePersistsAndRevokes(t *testing.T) {
	path := filepath.Join(t.TempDir(), GrantsFile)
	store, err := OpenGrantStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Lookup("click", "HRClient.exe"); ok {
		t.Fatal("empty store granted an action")
	}
	g, err := store.Add("click", `C:\Program Files\HR\HRClient.exe`, "DG Presenze")
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := store.Add("click", "hrclient.exe", "other"); again.ID != g.ID {
		t.Fatalf("duplicate grant: %+v vs %+v", again, g)
	}
	if _, err := store.Add("type", "notepad.exe", ""); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenGrantStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := reopened.Lookup("click", "HRCLIENT.EXE"); !ok || got.ID != g.ID || got.Uses != 1 || got.Title != "DG Presenze" {
		t.Fatalf("Lookup after reopen = %+v, %v", got, ok)
	}
	if _, ok := reopened.Lookup("type", "hrclient.exe"); ok {
		t.Fatal("a grant covers only its own tool")
	}
	if _, ok := reopened.Lookup("click", "notepad.exe"); ok {
		t.Fatal("a grant covers only its own application")
	}

	if n, err := reopened.Revoke(g.ID); err != nil || n != 1 {
		t.Fatalf("Revoke = %d, %v", n, err)
	}
	if _, ok := reopened.Lookup("click", "hrclient.exe"); ok {
		t.Fatal("revoked grant still allows")
	}
	if n, _ := reopened.Revoke("missing"); n != 0 {
		t.Fatalf("revoking a missing grant removed %d", n)
	}
	if n, err := reopened.Revoke(""); err != nil || n != 1 {
		t.Fatalf("revoke all = %d, %v", n, err)
	}
	final, _ := OpenGrantStore(path)
	if len(final.List()) != 0 {
		t.Fatalf("grants left after revoke all: %+v", final.List())
	}
}

func TestNilGrantStore(t *testing.T) {
	var store *GrantStore
	if _, ok := store.Lookup("click", "a.exe"); ok {
		t.Fatal("nil store granted")
	}
	if store.List() != nil {
		t.Fatal("nil store listed grants")
	}
}
