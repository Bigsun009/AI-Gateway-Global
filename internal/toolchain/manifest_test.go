package toolchain

import (
	"aigateway/internal/diagnostics"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func stage(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, item := range diagnostics.CheckTools(root).Items {
		p := filepath.Join(root, filepath.FromSlash(item.Path))
		if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			t.Fatal(e)
		}
		b := []byte("fixture")
		if strings.HasSuffix(p, ".exe") || strings.HasSuffix(p, ".dll") {
			b = make([]byte, 90)
			copy(b, "MZ")
			binary.LittleEndian.PutUint32(b[60:], 64)
			copy(b[64:], "PE\x00\x00")
			binary.LittleEndian.PutUint16(b[68:], 0x8664)
			binary.LittleEndian.PutUint16(b[84:], 2)
			binary.LittleEndian.PutUint16(b[88:], 0x20b)
		}
		if e := os.WriteFile(p, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	if e := os.MkdirAll(filepath.Join(root, "licenses"), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(root, "licenses", "test.txt"), []byte("fixture license"), 0600); e != nil {
		t.Fatal(e)
	}
	return root
}
func TestSealVerifyDrift(t *testing.T) {
	root := stage(t)
	ctx := context.Background()
	m, e := Seal(ctx, root)
	if e != nil || len(m.Files) != 18 {
		t.Fatal(e, len(m.Files))
	}
	if _, e = Verify(ctx, root); e != nil {
		t.Fatal(e)
	}
	if _, e = Seal(ctx, root); e == nil {
		t.Fatal("manifest overwritten")
	}
	p := filepath.Join(root, "licenses", "test.txt")
	if e = os.WriteFile(p, []byte("changed"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = Verify(ctx, root); e == nil {
		t.Fatal("changed file accepted")
	}
}
func TestSealRejectsUserDataAndCancel(t *testing.T) {
	root := stage(t)
	p := filepath.Join(root, "home", "personal.txt")
	os.MkdirAll(filepath.Dir(p), 0700)
	os.WriteFile(p, []byte("private"), 0600)
	if _, e := Seal(context.Background(), root); e == nil {
		t.Fatal("user file accepted")
	}
	os.Remove(p)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := Seal(ctx, root); e == nil {
		t.Fatal("cancelled seal")
	}
}
func TestEnvironmentAndOutputBound(t *testing.T) {
	t.Setenv("HERMES_API_KEY", "secret")
	s := strings.Join(Environment("root", "work", "windows"), "\n")
	for _, x := range []string{"GOPROXY=off", "CARGO_NET_OFFLINE=true", "GIT_TERMINAL_PROMPT=0", "MSYSTEM=UCRT64"} {
		if !strings.Contains(s, x) {
			t.Fatal(x)
		}
	}
	if strings.Contains(s, "secret") || strings.Contains(s, "HERMES_API_KEY") {
		t.Fatal("secret leak")
	}
	var b boundedOutput
	n, e := b.Write(make([]byte, outputLimit*2))
	if n != outputLimit*2 || e != nil || len(b.data) != outputLimit || !b.truncated {
		t.Fatal(n, e, len(b.data))
	}
}
