package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setup(t *testing.T) (*Catalog, string, string) {
	t.Helper()
	base := t.TempDir()
	app := filepath.Join(base, "AI Gateway")
	state := filepath.Join(app, "gateway-state")
	if e := os.MkdirAll(state, 0700); e != nil {
		t.Fatal(e)
	}
	c, e := Open(state, app)
	if e != nil {
		t.Fatal(e)
	}
	return c, base, state
}
func TestCatalogLifecycle(t *testing.T) {
	c, base, state := setup(t)
	existing := filepath.Join(base, "Мой проект")
	if e := os.Mkdir(existing, 0700); e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(existing, "данные.txt")
	if e := os.WriteFile(file, []byte("привет"), 0600); e != nil {
		t.Fatal(e)
	}
	a, e := c.Register("Мой проект", existing)
	if e != nil {
		t.Fatal(e)
	}
	if c.Snapshot().Active != a.ID {
		t.Fatal("first project not selected")
	}
	if entries, _ := os.ReadDir(existing); len(entries) != 1 {
		t.Fatal("registration modified project")
	}
	newPath := filepath.Join(base, "Новый проект")
	b, e := c.Create("Новый проект", newPath)
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{"input", "src", "docs", "build", "output", ".gateway"} {
		if i, e := os.Stat(filepath.Join(newPath, p)); e != nil || !i.IsDir() {
			t.Fatal(p, e)
		}
	}
	if e = c.Select(b.ID); e != nil {
		t.Fatal(e)
	}
	c, e = Open(state, filepath.Dir(state))
	if e != nil || c.Snapshot().Active != b.ID {
		t.Fatal(e)
	}
	if e = c.Unregister(a.ID); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(file)
	if e != nil || string(raw) != "привет" {
		t.Fatal("user file changed", e)
	}
	if e = c.Unregister(b.ID); e != nil {
		t.Fatal(e)
	}
	c, e = Open(state, filepath.Dir(state))
	if e != nil || len(c.Snapshot().Projects) != 0 || c.Snapshot().Active != "" {
		t.Fatal(e)
	}
}
func TestRejectOverlappingAndExisting(t *testing.T) {
	c, base, state := setup(t)
	p := filepath.Join(base, "project")
	if e := os.MkdirAll(filepath.Join(p, "sub"), 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := c.Register("project", p); e != nil {
		t.Fatal(e)
	}
	for _, r := range []string{p, filepath.Join(p, "sub"), base, filepath.Dir(state), state, "relative"} {
		if _, e := c.Register("other", r); e == nil {
			t.Fatalf("accepted %s", r)
		}
	}
	if _, e := c.Create("existing", p); e == nil {
		t.Fatal("overwrote existing")
	}
	if _, e := c.Create("bad\nname", filepath.Join(base, "new")); e == nil {
		t.Fatal("accepted invalid name")
	}
	if _, e := os.Stat(filepath.Join(base, "new")); !os.IsNotExist(e) {
		t.Fatal("created invalid project")
	}
}
func TestCorruptCatalogPreserved(t *testing.T) {
	_, _, state := setup(t)
	p := filepath.Join(state, "projects.json")
	raw := []byte(`{"version":99,"projects":[]}`)
	if e := os.WriteFile(p, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := Open(state, filepath.Dir(state)); e == nil {
		t.Fatal("accepted unknown schema")
	}
	b, e := os.ReadFile(p)
	if e != nil || string(b) != string(raw) {
		t.Fatal("corrupt data altered", e)
	}
}
func TestReadOnlyBounded(t *testing.T) {
	c, base, _ := setup(t)
	p := filepath.Join(base, "project")
	a, e := c.Create("project", p)
	if e != nil {
		t.Fatal(e)
	}
	for n, v := range map[string]string{"src/тест.txt": "текст\n", "src/binary": "\x00", "src/large": strings.Repeat("a", MaxPreview+1)} {
		if e = os.WriteFile(filepath.Join(p, filepath.FromSlash(n)), []byte(v), 0600); e != nil {
			t.Fatal(e)
		}
	}
	if v, e := c.Preview(a.ID, "src/тест.txt"); e != nil || v != "текст\n" {
		t.Fatal(v, e)
	}
	for _, n := range []string{"../other", "src/../other", "/etc/passwd", `C:\secret`, "src/binary", "src/large", "src", "src/тест.txt:stream"} {
		if _, e := c.Preview(a.ID, n); e == nil {
			t.Fatalf("accepted %q", n)
		}
	}
	d, e := c.List(a.ID, "src")
	if e != nil || len(d.Entries) != 3 {
		t.Fatal(d, e)
	}
	if _, e = c.List(a.ID, ".."); e == nil {
		t.Fatal("traversal")
	}
}
func TestExternalSymlinkRefused(t *testing.T) {
	c, base, _ := setup(t)
	p := filepath.Join(base, "project")
	a, e := c.Create("project", p)
	if e != nil {
		t.Fatal(e)
	}
	outside := filepath.Join(base, "secret.txt")
	if e = os.WriteFile(outside, []byte("private"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink(outside, filepath.Join(p, "link")); e != nil {
		t.Skip("symlink creation unavailable", e)
	}
	if _, e = c.Preview(a.ID, "link"); e == nil {
		t.Fatal("escape")
	}
	d, e := c.List(a.ID, ".")
	if e != nil {
		t.Fatal(e)
	}
	for _, v := range d.Entries {
		if v.Name == "link" && v.Kind != "other" {
			t.Fatal("link offered as file")
		}
	}
}
func TestDirectoryLimit(t *testing.T) {
	c, base, _ := setup(t)
	p := filepath.Join(base, "project")
	a, e := c.Create("project", p)
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i <= MaxEntries; i++ {
		f, e := os.CreateTemp(filepath.Join(p, "output"), "f-")
		if e != nil {
			t.Fatal(e)
		}
		f.Close()
	}
	d, e := c.List(a.ID, "output")
	if e != nil || !d.Truncated || len(d.Entries) != MaxEntries {
		t.Fatal(d.Truncated, len(d.Entries), e)
	}
}

func TestFailedCommitPreservesProject(t *testing.T) {
	c, base, state := setup(t)
	p := filepath.Join(base, "project")
	if e := os.Mkdir(filepath.Join(state, "projects.json"), 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := c.Create("project", p); e == nil {
		t.Fatal("accepted failed commit")
	}
	if len(c.Snapshot().Projects) != 0 {
		t.Fatal("published failed commit")
	}
	if i, e := os.Stat(p); e != nil || !i.IsDir() {
		t.Fatal("user directory removed", e)
	}
	if _, e := c.Register("project", p); e == nil {
		t.Fatal("mutations accepted after ambiguous commit")
	}
}
