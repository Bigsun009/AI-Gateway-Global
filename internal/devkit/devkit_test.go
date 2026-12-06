package devkit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, root, ver string) {
	t.Helper()
	p := filepath.Join(root, "components", "go", ver)
	if e := os.MkdirAll(filepath.Join(p, "go", "bin"), 0700); e != nil {
		t.Fatal(e)
	}
	data := []byte("fixture-" + ver)
	list := []byte(fmt.Sprintf("%x  go/bin/go.exe\n", sha256.Sum256(data)))
	m := Manifest{1, "go", ver, "sdk", "windows-amd64", "go/bin/go.exe", 1, fmt.Sprintf("%x", sha256.Sum256(list))}
	b, _ := json.Marshal(m)
	for n, d := range map[string][]byte{"go/bin/go.exe": data, "files.sha256": list, "manifest.json": b} {
		if e := os.WriteFile(filepath.Join(p, filepath.FromSlash(n)), d, 0600); e != nil {
			t.Fatal(e)
		}
	}
}
func TestVersionActivationAndTampering(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "1.0")
	fixture(t, root, "2.0")
	ctx := context.Background()
	if e := Activate(ctx, root, "go", "1.0"); e != nil {
		t.Fatal(e)
	}
	r, e := Inventory(root)
	if e != nil || len(r.Components) != 1 || r.Components[0].Version != "1.0" {
		t.Fatal(r, e)
	}
	if e = Activate(ctx, root, "go", "2.0"); e != nil {
		t.Fatal(e)
	}
	if e = Activate(ctx, root, "go", "1.0"); e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(root, "components", "go", "2.0", "go", "bin", "go.exe")
	if e = os.WriteFile(p, []byte("changed"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = Activate(ctx, root, "go", "2.0"); e == nil {
		t.Fatal("tampering accepted")
	}
	r, e = Inventory(root)
	if e != nil || r.Components[0].Version != "1.0" {
		t.Fatal(r, e)
	}
	if _, e = Verify(ctx, root, "go", "../1.0"); e == nil {
		t.Fatal("traversal")
	}
}
func TestExtraFileAndCancel(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "1.0")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := Verify(ctx, root, "go", "1.0"); e == nil {
		t.Fatal("cancelled verify")
	}
	if e := os.WriteFile(filepath.Join(root, "components", "go", "1.0", "extra"), []byte("x"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := Verify(context.Background(), root, "go", "1.0"); e == nil {
		t.Fatal("extra file")
	}
}
func TestMCPReadOnlyAndProject(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "1.0")
	if e := Activate(context.Background(), root, "go", "1.0"); e != nil {
		t.Fatal(e)
	}
	in := strings.Join([]string{`{"jsonrpc":"2.0","id":0,"method":"tools/list"}`, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"devkit_inventory","arguments":{}}}`, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"devkit_go_build","arguments":{"path":"elsewhere"}}}`}, "\n") + "\n"
	for _, p := range []string{"", "approved"} {
		var out bytes.Buffer
		if e := MCPProject(strings.NewReader(in), &out, root, p); e != nil {
			t.Fatal(e)
		}
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		if len(lines) != 5 {
			t.Fatal(out.String())
		}
		if !strings.Contains(lines[0], "Initialize first") || !strings.Contains(lines[1], "2025-06-18") || strings.Contains(lines[2], "devkit_go_build") != (p != "") || !strings.Contains(lines[3], "1.0") || !strings.Contains(lines[4], "-32602") {
			t.Fatal(out.String())
		}
	}
}
func TestProjectScope(t *testing.T) {
	root := t.TempDir()
	p := t.TempDir()
	if _, e := Project(root, p); e == nil {
		t.Fatal("no go.mod")
	}
	if e := os.WriteFile(filepath.Join(p, "go.mod"), []byte("module test\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := Project(root, p); e != nil {
		t.Fatal(e)
	}
	if _, e := Project(root, "relative"); e == nil {
		t.Fatal("relative")
	}
	if _, e := Project(root, root); e == nil {
		t.Fatal("inside devkit")
	}
}
