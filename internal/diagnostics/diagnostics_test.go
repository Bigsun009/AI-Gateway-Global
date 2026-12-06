package diagnostics

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func syntheticPE() []byte {
	b := make([]byte, 90)
	copy(b, "MZ")
	binary.LittleEndian.PutUint32(b[60:], 64)
	copy(b[64:], "PE\x00\x00")
	binary.LittleEndian.PutUint16(b[68:], 0x8664)
	binary.LittleEndian.PutUint16(b[84:], 2)
	binary.LittleEndian.PutUint16(b[88:], 0x20b)
	return b
}
func TestPortableInventory(t *testing.T) {
	root := filepath.Join(t.TempDir(), "русская папка", "msys2")
	if CheckTools(root).Ready {
		t.Fatal("missing root accepted")
	}
	for _, name := range required {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		b := []byte("fixture")
		if strings.HasSuffix(name, ".exe") || strings.HasSuffix(name, ".dll") {
			b = syntheticPE()
		}
		if err := os.WriteFile(p, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if v := CheckTools(root); !v.Ready || len(v.Items) != len(required) {
		t.Fatal(v)
	}
	p := filepath.Join(root, "usr/bin/git.exe")
	if err := os.WriteFile(p, []byte("not PE"), 0600); err != nil {
		t.Fatal(err)
	}
	v := CheckTools(root)
	if v.Ready || v.Items[1].State != "invalid_pe64" {
		t.Fatal(v)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if v := CheckTools(root); v.Ready || v.Items[1].State != "missing" {
		t.Fatal(v)
	}
	outside := filepath.Join(t.TempDir(), "git.exe")
	if err := os.WriteFile(outside, syntheticPE(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, p); err != nil {
		t.Skip("symlink unavailable")
	}
	if v := CheckTools(root); v.Ready || v.Items[1].State != "outside_root" {
		t.Fatal(v)
	}
}
func TestPortableRoot(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "gateway.cfg")
	if err := os.WriteFile(p, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, "toolchains", "msys2")
	if got, err := Root(p, ""); err != nil || got != want {
		t.Fatal(got, err)
	}
	if _, err := Root(p, "relative"); err == nil {
		t.Fatal("relative override")
	}
}
