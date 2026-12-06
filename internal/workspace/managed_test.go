package workspace

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func managedFixture(t *testing.T) (*Catalog, Project, string, string, string) {
	t.Helper()
	c, base, state := setup(t)
	p, e := c.Create("Проект", filepath.Join(base, "Исходники"))
	if e != nil {
		t.Fatal(e)
	}
	root := filepath.Join(base, "Файлы чата")
	if e = os.Mkdir(root, 0700); e != nil {
		t.Fatal(e)
	}
	if e = c.SetManagedRoot(root); e != nil {
		t.Fatal(e)
	}
	return c, p, root, base, state
}

func TestManagedRootPersistenceAndOutput(t *testing.T) {
	c, p, root, _, state := managedFixture(t)
	c, e := Open(state, filepath.Dir(state))
	if e != nil {
		t.Fatal(e)
	}
	if c.Snapshot().ManagedRoot != root {
		t.Fatal("root not persisted")
	}
	// The old project's output directory is not needed in managed mode.
	if e = os.Remove(filepath.Join(p.Root, "output")); e != nil {
		t.Fatal(e)
	}
	s, e := c.OpenScope(p.ID, taskID, true)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	info, e := s.StorageInfo()
	if e != nil || info.Mode != "managed" || info.Root != root || !info.Writable || info.Attachments != "@managed/Attachments" {
		t.Fatal(info, e)
	}
	wantDir := filepath.Join(root, "Projects", p.ID, "Results", "gateway-"+taskID)
	if info.Results != wantDir {
		t.Fatal(info.Results, wantDir)
	}
	if e = os.WriteFile(filepath.Join(p.Root, "input", "source.txt"), []byte("original"), 0600); e != nil {
		t.Fatal(e)
	}
	if got, e := s.Read("input/source.txt"); e != nil || got != "original" {
		t.Fatal(got, e)
	}
	d, e := s.List(".")
	if e != nil || len(d.Entries) == 0 || d.Entries[0].Name != "@managed" {
		t.Fatal(d, e)
	}
	rel, e := s.WriteNew("результат.txt", "готово")
	if e != nil || rel != "@managed/Results/gateway-"+taskID+"/результат.txt" {
		t.Fatal(rel, e)
	}
	raw, e := os.ReadFile(filepath.Join(wantDir, "результат.txt"))
	if e != nil || string(raw) != "готово" {
		t.Fatal(string(raw), e)
	}
	if _, e = s.WriteNew("результат.txt", "overwrite"); e == nil {
		t.Fatal("overwrite")
	}
	if _, e = os.Stat(filepath.Join(p.Root, "output")); !os.IsNotExist(e) {
		t.Fatal("legacy write", e)
	}
	if got, e := s.Read(rel); e != nil || got != "готово" {
		t.Fatal(got, e)
	}
	if got, e := c.Preview(p.ID, rel); e != nil || got != "готово" {
		t.Fatal(got, e)
	}
	for _, path := range []string{"@managed/../input/source.txt", "@managed/Results/../../secret", "@managed/Sessions", "@managed/Results/.gateway-stage"} {
		if _, e = s.Read(path); e == nil {
			t.Fatal("accepted", path)
		}
	}
	for _, name := range []string{"../outside", "CON.txt", "COM¹.txt", "NUL .txt", "bad.", "x:stream", "A/B", "x\\y"} {
		if _, e = s.WriteNew(name, "bad"); e == nil {
			t.Fatal("accepted", name)
		}
	}
}
func TestManagedAttachmentImportAndIsolation(t *testing.T) {
	c, p, root, base, _ := managedFixture(t)
	source := filepath.Join(base, "вложение.bin")
	raw := bytes.Repeat([]byte{0, 255, 42, 3}, 40000)
	if e := os.WriteFile(source, raw, 0600); e != nil {
		t.Fatal(e)
	}
	rel, e := c.ImportAttachment(p.ID, source)
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(root, "Projects", p.ID, filepath.FromSlash(strings.TrimPrefix(rel, "@managed/")))
	for _, path := range []string{source, file} {
		b, e := os.ReadFile(path)
		if e != nil || !bytes.Equal(b, raw) {
			t.Fatal(path, e)
		}
	}
	if other, e := c.ImportAttachment(p.ID, source); e != nil || other == rel {
		t.Fatal(other, e)
	}
	text := filepath.Join(base, "текст.txt")
	if e = os.WriteFile(text, []byte("данные"), 0600); e != nil {
		t.Fatal(e)
	}
	tr, e := c.ImportAttachment(p.ID, text)
	if e != nil {
		t.Fatal(e)
	}
	s, e := c.OpenScope(p.ID, taskID, false)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if got, e := s.Read(tr); e != nil || got != "данные" {
		t.Fatal(got, e)
	}
	if _, e = s.WriteNew("bad.txt", "bad"); e == nil {
		t.Fatal("read only grant wrote")
	}
	other, e := c.Create("Другой", filepath.Join(base, "Другой"))
	if e != nil {
		t.Fatal(e)
	}
	o, e := c.OpenScope(other.ID, taskID, false)
	if e != nil {
		t.Fatal(e)
	}
	defer o.Close()
	if _, e = o.Read(tr); e == nil {
		t.Fatal("cross-project attachment")
	}
	if _, e = c.ImportAttachment("invalid", text); e == nil {
		t.Fatal("invalid project")
	}
	if _, e = c.ImportAttachment(p.ID, root); e == nil {
		t.Fatal("directory")
	}
	large := filepath.Join(base, "large.bin")
	f, e := os.Create(large)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(MaxAttachment + 1); e != nil {
		f.Close()
		t.Fatal(e)
	}
	f.Close()
	if _, e = c.ImportAttachment(p.ID, large); e == nil {
		t.Fatal("oversize accepted")
	}
}
func TestManagedInvalidRootNoFallback(t *testing.T) {
	c, p, root, base, state := managedFixture(t)
	for _, invalid := range []string{p.Root, filepath.Dir(state), base, "relative", filepath.Join(base, "missing")} {
		if e := c.SetManagedRoot(invalid); e == nil {
			t.Fatal("invalid root", invalid)
		}
	}
	if c.Snapshot().ManagedRoot != root {
		t.Fatal("failed change lost setting")
	}
	if _, e := c.Register("overlap", root); e == nil {
		t.Fatal("overlap accepted")
	}
	if e := os.Rename(root, root+"-offline"); e != nil {
		t.Fatal(e)
	}
	if s, e := c.OpenScope(p.ID, taskID, true); e == nil {
		s.Close()
		t.Fatal("fell back to old output")
	}
	if c.Snapshot().ManagedRoot != root {
		t.Fatal("lost root")
	}
	if e := os.Rename(root+"-offline", root); e != nil {
		t.Fatal(e)
	}
	s, e := c.OpenScope(p.ID, taskID, true)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if _, e = s.WriteNew("one.txt", "one"); e != nil {
		t.Fatal(e)
	}
	old := filepath.Join(root, "Projects", p.ID, "Results")
	if e = os.Rename(old, old+"-moved"); e == nil {
		if e = os.Mkdir(old, 0700); e != nil {
			t.Fatal(e)
		}
		if _, e = s.WriteNew("two.txt", "two"); e == nil {
			t.Fatal("redirected result")
		}
	}
}
func TestManagedRejectLinkedFoldersAndSources(t *testing.T) {
	c, p, root, base, _ := managedFixture(t)
	if e := os.Symlink(p.Root, filepath.Join(root, "Projects")); e != nil {
		t.Skip("symlinks unavailable", e)
	}
	if s, e := c.OpenScope(p.ID, taskID, true); e == nil {
		s.Close()
		t.Fatal("linked Projects accepted")
	}
	if e := os.Remove(filepath.Join(root, "Projects")); e != nil {
		t.Fatal(e)
	}
	src := filepath.Join(base, "original.txt")
	if e := os.WriteFile(src, []byte("a"), 0600); e != nil {
		t.Fatal(e)
	}
	link := filepath.Join(base, "alias.txt")
	if e := os.Symlink(src, link); e != nil {
		t.Fatal(e)
	}
	if _, e := c.ImportAttachment(p.ID, link); e == nil {
		t.Fatal("linked source accepted")
	}
}

func TestManagedClearExplicitPreservesData(t *testing.T) {
	c, p, root, _, state := managedFixture(t)
	s, e := c.OpenScope(p.ID, taskID, true)
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.WriteNew("result.txt", "preserve")
	s.Close()
	if e != nil {
		t.Fatal(e)
	}
	if e = c.SetManagedRoot(""); e == nil {
		t.Fatal("empty root accepted")
	}
	if e = c.ClearManagedRoot(); e != nil {
		t.Fatal(e)
	}
	c, e = Open(state, filepath.Dir(state))
	if e != nil || c.Snapshot().ManagedRoot != "" {
		t.Fatal(e)
	}
	b, e := os.ReadFile(filepath.Join(root, "Projects", p.ID, "Results", "gateway-"+taskID, "result.txt"))
	if e != nil || string(b) != "preserve" {
		t.Fatal(string(b), e)
	}
	raw, e := os.ReadFile(filepath.Join(state, "projects.json"))
	if e != nil || bytes.Contains(raw, []byte("managed_root")) {
		t.Fatal(string(raw), e)
	}
}
