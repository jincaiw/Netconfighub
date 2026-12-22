package gitstore

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestSnapshotUsesCommittedContent(t *testing.T) {
	path := t.TempDir()
	store, err := NewStore(path, "QA", "qa@local", "", false, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.WriteConfig("vendor", "router", "old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "vendor", "router", "running-config.txt"), []byte("uncommitted"), 0600); err != nil {
		t.Fatal(err)
	}
	if v, err := store.ReadLatestConfig("vendor", "router"); v != "old" || err != nil {
		t.Fatalf("read %q: %v", v, err)
	}
	saved, err := store.WriteSnapshot("vendor", "router", "uncommitted")
	if err != nil || saved.Revision == "" || !saved.Changed {
		t.Fatal("uncommitted file was silently accepted", err)
	}
}

func TestConcurrentSnapshots(t *testing.T) {
	store, err := NewStore(t.TempDir(), "QA", "qa@local", "", false, "")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 15; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			name := fmt.Sprintf("router-%d", idx%4)
			value := fmt.Sprintf("config-%d", idx)
			saved, err := store.WriteSnapshot("vendor", name, value)
			if err != nil {
				t.Error(err)
				return
			}
			got, err := store.ReadConfigAtRevision("vendor", name, saved.Revision)
			if err != nil || got != value {
				t.Errorf("got %q, expected %q, %v", got, value, err)
			}
		}(i)
	}
	wg.Wait()
}
