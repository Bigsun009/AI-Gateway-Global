package devkit

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestNewLayoutAndMixedRejection(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "1.0")
	if e := os.MkdirAll(filepath.Join(root, "SDK"), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.Rename(filepath.Join(root, "components", "go"), filepath.Join(root, "SDK", "Go")); e != nil {
		t.Fatal(e)
	}
	if _, e := Inventory(root); e == nil {
		t.Fatal("mixed layout accepted")
	}
	if e := os.Remove(filepath.Join(root, "components")); e != nil {
		t.Fatal(e)
	}
	if e := Activate(context.Background(), root, "go", "1.0"); e != nil {
		t.Fatal(e)
	}
	entry, e := ActivePath(context.Background(), root, "go")
	if e != nil || entry != filepath.Join(root, "SDK", "Go", "1.0", "go", "bin", "go.exe") {
		t.Fatal(entry, e)
	}
	if _, e := os.Stat(filepath.Join(root, "Data", "Registry")); e != nil {
		t.Fatal(e)
	}
	if DisplayName("mingw") != "MinGW" || DisplayName("node") != "Node.js" {
		t.Fatal("display name")
	}
	r, e := Inventory(root)
	if e != nil || len(r.Components) != 1 || r.Components[0].ID != "go" {
		t.Fatal(r, e)
	}
}
