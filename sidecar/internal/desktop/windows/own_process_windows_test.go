//go:build windows

package windows

import (
	"errors"
	"os"
	"testing"
)

func TestOwnProcessesIncludesParentAndItsChildren(t *testing.T) {
	calls := 0
	own := &ownProcesses{
		parent: 100,
		self:   101,
		snapshot: func() (map[uint32]uint32, error) {
			calls++
			return map[uint32]uint32{
				100: 1,   // the app
				101: 100, // this sidecar
				102: 100, // Dive Bar popup process
				103: 100, // Overlay popup process
				200: 1,   // the user's application
				201: 200, // its child
			}, nil
		},
	}
	for pid, want := range map[uint32]bool{100: true, 102: true, 103: true, 101: false, 200: false, 201: false, 0: false} {
		if got := own.contains(pid); got != want {
			t.Errorf("contains(%d) = %v, want %v", pid, got, want)
		}
	}
	if calls != 1 {
		t.Fatalf("snapshot taken %d times within the TTL, want 1", calls)
	}
}

func TestOwnProcessesKeepsListWhenSnapshotFails(t *testing.T) {
	fail := false
	own := &ownProcesses{
		parent: 100,
		snapshot: func() (map[uint32]uint32, error) {
			if fail {
				return nil, errors.New("snapshot failed")
			}
			return map[uint32]uint32{102: 100}, nil
		},
	}
	if !own.contains(102) {
		t.Fatal("child not recognised")
	}
	fail = true
	own.refresh()
	if !own.contains(102) {
		t.Fatal("a failed snapshot dropped the known children")
	}
}

func TestOwnProcessesWithoutParent(t *testing.T) {
	own := &ownProcesses{snapshot: func() (map[uint32]uint32, error) { t.Fatal("no snapshot expected"); return nil, nil }}
	if own.contains(42) {
		t.Fatal("no parent means nothing is own")
	}
}

func TestProcessParentsSeesThisProcess(t *testing.T) {
	parents, err := processParents()
	if err != nil {
		t.Fatalf("processParents: %v", err)
	}
	if got := parents[uint32(os.Getpid())]; got != uint32(os.Getppid()) {
		t.Fatalf("parent of this process = %d, want %d", got, os.Getppid())
	}
}
