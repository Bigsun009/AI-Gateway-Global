package toolchain

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestPackPortable(t *testing.T) {
	root := stage(t)
	ctx := context.Background()
	m, e := Seal(ctx, root)
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	base := filepath.Join(dir, "base.zip")
	f, e := os.Create(base)
	if e != nil {
		t.Fatal(e)
	}
	z := zip.NewWriter(f)
	for _, n := range []string{"AI-Gateway-test.exe", "gateway.example.cfg", "licenses/test.txt"} {
		w, e := z.Create(n)
		if e != nil {
			t.Fatal(e)
		}
		io.WriteString(w, "fixture")
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	f.Close()
	out := filepath.Join(dir, "out.zip")
	if e = PackPortable(ctx, base, root, out); e != nil {
		t.Fatal(e)
	}
	r, e := zip.OpenReader(out)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if len(r.File) != 22+len(m.Directories) {
		t.Fatal(len(r.File))
	}
	if e = PackPortable(ctx, base, root, out); e == nil {
		t.Fatal("overwrote output")
	}
	if e = PackPortable(ctx, base, root, filepath.Join(root, "bad.zip")); e == nil {
		t.Fatal("output inside root accepted")
	}
}
