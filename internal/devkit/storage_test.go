package devkit

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPermanentDirectoryExecution(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "1.0")
	base := filepath.Join(root, "components", "go")
	if e := os.WriteFile(filepath.Join(base, "active.txt"), []byte("1.0\n"), 0600); e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	p, e := ActivePath(ctx, root, "go")
	if e != nil || p != filepath.Join(base, "1.0", "go", "bin", "go.exe") {
		t.Fatal(p, e)
	}
	if _, e = os.Stat(filepath.Join(root, "Data", "Cache")); !os.IsNotExist(e) {
		t.Fatal("cache created", e)
	}
	if e = os.WriteFile(p, []byte("tamper"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = ActivePath(ctx, root, "go"); e == nil {
		t.Fatal("tampering accepted")
	}
}
func TestPackedVersionRejected(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "1.0")
	base := filepath.Join(root, "components", "go")
	if e := os.WriteFile(filepath.Join(base, "1.0.pack.json"), []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := Verify(context.Background(), root, "go", "1.0"); e == nil {
		t.Fatal("mixed representation accepted")
	}
	if e := os.RemoveAll(filepath.Join(base, "1.0")); e != nil {
		t.Fatal(e)
	}
	if _, e := Verify(context.Background(), root, "go", "1.0"); e == nil {
		t.Fatal("packed representation accepted")
	}
}
