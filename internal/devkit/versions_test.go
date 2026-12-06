package devkit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestVersionsIncludesInactiveAndBroken(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "1.0")
	fixture(t, root, "2.0")
	if e := os.WriteFile(filepath.Join(root, "components", "go", "active.txt"), []byte("2.0\n"), 0600); e != nil {
		t.Fatal(e)
	}
	fixture(t, root, "3.0")
	if e := os.Remove(filepath.Join(root, "components", "go", "3.0", "manifest.json")); e != nil {
		t.Fatal(e)
	}
	r, e := Versions(context.Background(), root)
	if e != nil || len(r.Versions) != 3 {
		t.Fatal(r, e)
	}
	if r.Versions[0].Active || r.Versions[0].Representation != "directory" || !r.Versions[1].Active || r.Versions[1].Representation != "directory" || r.Versions[2].State != "invalid" {
		t.Fatal(r)
	}
	if _, e = os.Stat(filepath.Join(root, "Data", "Cache")); !os.IsNotExist(e) {
		t.Fatal("inventory materialized cache", e)
	}
	a, e := Inventory(root)
	if e != nil || len(a.Components) != 1 || a.Components[0].Version != "2.0" {
		t.Fatal(a, e)
	}
}
func TestVersionsNoSelectorAndCancellation(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "1.0")
	r, e := Versions(context.Background(), root)
	if e != nil || len(r.Versions) != 1 || r.Versions[0].Active {
		t.Fatal(r, e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = Versions(ctx, root); e == nil {
		t.Fatal("cancelled scan succeeded")
	}
}

func TestVersionsMixedMissingAndLimit(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "1.0")
	if e := os.WriteFile(filepath.Join(root, "components", "go", "1.0.pack.json"), []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	base := filepath.Join(root, "components", "go")
	if e := os.WriteFile(filepath.Join(base, "active.txt"), []byte("9.0\n"), 0600); e != nil {
		t.Fatal(e)
	}
	r, e := Versions(context.Background(), root)
	if e != nil || len(r.Versions) != 2 || r.Versions[0].State != "invalid" || !r.Versions[1].Active || r.Versions[1].State != "invalid" {
		t.Fatal(r, e)
	}
	for i := 0; i < maxVersionEntries; i++ {
		if e := os.Mkdir(filepath.Join(base, fmt.Sprintf("v%d", i)), 0700); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := Versions(context.Background(), root); e == nil {
		t.Fatal("limit accepted")
	}
}
