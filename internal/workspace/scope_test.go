package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const taskID = "0123456789abcdef0123456789abcdef"

func TestScopePathsAndNewOutputs(t *testing.T) {
	c, base, _ := setup(t)
	p := filepath.Join(base, "project")
	v, e := c.Create("project", p)
	if e != nil {
		t.Fatal(e)
	}
	for name, content := range map[string]string{"input/test.txt": "abc", ".gateway/private.txt": "secret", "input/large.txt": strings.Repeat("a", MaxPreview+1)} {
		if e = os.WriteFile(filepath.Join(p, filepath.FromSlash(name)), []byte(content), 0600); e != nil {
			t.Fatal(e)
		}
	}
	s, e := c.OpenScope(v.ID, taskID, true)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	d, e := s.List(".")
	if e != nil {
		t.Fatal(e)
	}
	for _, x := range d.Entries {
		if strings.HasPrefix(x.Name, ".") {
			t.Fatal("hidden", x)
		}
	}
	if got, e := s.Read("input/test.txt"); e != nil || got != "abc" {
		t.Fatal(got, e)
	}
	for _, path := range []string{".gateway/private.txt", "../escape", "input/../input/test.txt", "input/large.txt", "input/test.txt:stream", "input\\test.txt", "/etc/passwd"} {
		if _, e = s.Read(path); e == nil {
			t.Fatal("accepted", path)
		}
	}
	if _, e = s.WriteNew("result.md", "first"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.WriteNew("result.md", "second"); e == nil {
		t.Fatal("overwrote")
	}
	resultDir := filepath.Join(p, "output", "gateway-"+taskID)
	if data, err := os.ReadFile(filepath.Join(resultDir, "result.md")); err != nil || string(data) != "first" {
		t.Fatal(string(data), err)
	}
	if files, err := os.ReadDir(resultDir); err != nil || len(files) != 1 || files[0].Name() != "result.md" {
		t.Fatal(files, err)
	}
	if e = os.Rename(filepath.Join(p, "output", "gateway-"+taskID), filepath.Join(p, "output", "moved")); e == nil {
		if _, e = s.WriteNew("more.md", "bad"); e == nil {
			t.Fatal("accepted moved directory")
		}
	}
}
func TestScopeRejectLinks(t *testing.T) {
	c, base, _ := setup(t)
	p := filepath.Join(base, "project")
	v, e := c.Create("project", p)
	if e != nil {
		t.Fatal(e)
	}
	secret := filepath.Join(base, "secret.txt")
	if e = os.WriteFile(secret, []byte("secret"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink(secret, filepath.Join(p, "outside.txt")); e != nil {
		t.Skip("symlinks unavailable", e)
	}
	if e = os.Symlink(filepath.Join(p, ".gateway"), filepath.Join(p, "alias")); e != nil {
		t.Skip("directory symlinks unavailable", e)
	}
	s, e := c.OpenScope(v.ID, taskID, false)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if _, e = s.Read("outside.txt"); e == nil {
		t.Fatal("external symlink")
	}
	if _, e = s.List("alias"); e == nil {
		t.Fatal("internal alias")
	}
	if e = os.Remove(filepath.Join(p, "output")); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink(base, filepath.Join(p, "output")); e != nil {
		t.Fatal(e)
	}
	if w, e := c.OpenScope(v.ID, taskID, true); e == nil {
		w.Close()
		t.Fatal("output link accepted")
	}
}
