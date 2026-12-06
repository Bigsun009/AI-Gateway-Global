package workspace

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Entry struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}
type Directory struct {
	Path      string  `json:"path"`
	Entries   []Entry `json:"entries"`
	Truncated bool    `json:"truncated"`
}

// fs.ValidPath plus Windows-specific separator/ADS checks. Do not normalize
// traversal into a valid path; reject it before any file operation.
func relative(p string) (string, error) {
	if len(p) > 8192 || !fs.ValidPath(p) || strings.ContainsAny(p, `\:`) || strings.ContainsFunc(p, unicode.IsControl) {
		return "", fmt.Errorf("invalid relative path")
	}
	v, err := filepath.Localize(p)
	if err != nil {
		return "", err
	}
	return v, nil
}
func (c *Catalog) List(id, rel string) (Directory, error) {
	if s, err := c.ownerManagedScope(id, rel); err != nil {
		return Directory{}, err
	} else if s != nil {
		defer s.Close()
		return s.List(rel)
	}
	p, err := c.Project(id)
	if err != nil {
		return Directory{}, err
	}
	v, err := relative(rel)
	if err != nil {
		return Directory{}, err
	}
	r, err := openRoot(p.Root)
	if err != nil {
		return Directory{}, err
	}
	defer r.Close()
	return listRoot(r, v, rel)
}
func listRoot(r *os.Root, v, rel string) (Directory, error) {
	info, err := r.Stat(v)
	if err != nil {
		return Directory{}, err
	}
	if !info.IsDir() {
		return Directory{}, fmt.Errorf("not a directory")
	}
	f, err := r.OpenFile(v, readFlags, 0)
	if err != nil {
		return Directory{}, err
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil || !i.IsDir() || !os.SameFile(info, i) {
		return Directory{}, fmt.Errorf("directory changed")
	}
	items, err := f.ReadDir(MaxEntries + 1)
	if err != nil && err != io.EOF {
		return Directory{}, err
	}
	out := Directory{Path: rel, Entries: []Entry{}, Truncated: len(items) > MaxEntries}
	if out.Truncated {
		items = items[:MaxEntries]
	}
	for _, d := range items {
		k := "other"
		if d.IsDir() {
			k = "directory"
		} else if d.Type().IsRegular() {
			k = "file"
		}
		out.Entries = append(out.Entries, Entry{d.Name(), k})
	}
	sort.Slice(out.Entries, func(i, j int) bool { return out.Entries[i].Name < out.Entries[j].Name })
	return out, nil
}
func (c *Catalog) Preview(id, rel string) (string, error) {
	if s, err := c.ownerManagedScope(id, rel); err != nil {
		return "", err
	} else if s != nil {
		defer s.Close()
		return s.Read(rel)
	}
	p, err := c.Project(id)
	if err != nil {
		return "", err
	}
	v, err := relative(rel)
	if err != nil {
		return "", err
	}
	r, err := openRoot(p.Root)
	if err != nil {
		return "", err
	}
	defer r.Close()
	return previewRoot(r, v)
}
func previewRoot(r *os.Root, v string) (string, error)       { return previewRootMode(r, v, false) }
func previewRootNoLink(r *os.Root, v string) (string, error) { return previewRootMode(r, v, true) }
func previewRootMode(r *os.Root, v string, noLink bool) (string, error) {
	stat := r.Stat
	if noLink {
		stat = r.Lstat
	}
	info, err := stat(v)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxPreview {
		return "", fmt.Errorf("preview supports only regular UTF-8 files up to 16 KiB")
	}
	f, err := r.OpenFile(v, readFlags, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil || !i.Mode().IsRegular() || !os.SameFile(info, i) {
		return "", fmt.Errorf("file changed")
	}
	b, err := io.ReadAll(io.LimitReader(f, MaxPreview+1))
	if err != nil {
		return "", err
	}
	if len(b) > MaxPreview || !utf8.Valid(b) || strings.ContainsFunc(string(b), func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }) {
		return "", fmt.Errorf("file exceeds preview limit or is not UTF-8 text")
	}
	after, err := f.Stat()
	if err != nil || after.Size() != int64(len(b)) || i.Size() != after.Size() || !i.ModTime().Equal(after.ModTime()) {
		return "", fmt.Errorf("file changed during read")
	}
	current, err := stat(v)
	if err != nil || !os.SameFile(i, current) || current.Size() != after.Size() || !current.ModTime().Equal(after.ModTime()) {
		return "", fmt.Errorf("file changed during read")
	}
	return string(b), nil
}
