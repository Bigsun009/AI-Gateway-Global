// Package workspace owns only project metadata and bounded read-only filesystem
// access. User directories are never moved, removed or silently rewritten.
package workspace

import (
	"aigateway/internal/durable"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const MaxProjects = 128
const maxCatalog = 512 << 10
const MaxEntries = 200
const MaxPreview = 16 << 10

type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Root string `json:"root"`
}
type Snapshot struct {
	Version     int       `json:"version"`
	Active      string    `json:"active,omitempty"`
	ManagedRoot string    `json:"managed_root,omitempty"`
	Projects    []Project `json:"projects"`
}
type Catalog struct {
	mu           sync.Mutex
	dir, appRoot string
	data         Snapshot
	failed       bool
}

// Open is called only while the service's OS ownership lock is held. Catalog
// mutations share the service admission lock while HTTP is running.
func Open(dir, appRoot string) (*Catalog, error) {
	app, err := canonicalDir(appRoot)
	if err != nil {
		return nil, err
	}
	d, err := canonicalDir(dir)
	if err != nil {
		return nil, err
	}
	c := &Catalog{dir: d, appRoot: app, data: Snapshot{Version: 1, Projects: []Project{}}}
	p := filepath.Join(d, "projects.json")
	f, err := os.Open(p)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, fmt.Errorf("project catalog is not a regular file")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxCatalog+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxCatalog {
		return nil, fmt.Errorf("project catalog exceeds limit")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var snap Snapshot
	var extra any
	if dec.Decode(&snap) != nil || dec.Decode(&extra) != io.EOF {
		return nil, fmt.Errorf("invalid project catalog; preserved unchanged")
	}
	if err = c.validate(snap); err != nil {
		return nil, err
	}
	c.data = snap
	return c, nil
}
func validName(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && utf8.ValidString(s) && len([]rune(s)) <= 100 && !strings.ContainsFunc(s, unicode.IsControl)
}
func validID(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 16 && strings.ToLower(s) == s
}
func localAbsolute(p string) bool {
	return filepath.IsAbs(p) && len(p) <= 8192 && utf8.ValidString(p) && !strings.ContainsFunc(p, unicode.IsControl) && !(runtime.GOOS == "windows" && strings.HasPrefix(p, `\\`))
}
func same(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
func within(base, p string) bool {
	if same(base, p) {
		return true
	}
	rel, e := filepath.Rel(base, p)
	return e == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
func overlap(a, b string) bool { return within(a, b) || within(b, a) }
func canonicalDir(p string) (string, error) {
	if !localAbsolute(p) {
		return "", fmt.Errorf("absolute local directory required")
	}
	p, err := filepath.EvalSymlinks(filepath.Clean(p))
	if err != nil {
		return "", err
	}
	if !localAbsolute(p) {
		return "", fmt.Errorf("resolved directory is not local")
	}
	i, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	if !i.IsDir() {
		return "", fmt.Errorf("not a directory")
	}
	return p, nil
}
func (c *Catalog) validRoot(p string) bool {
	return localAbsolute(p) && same(filepath.Clean(p), p) && !same(filepath.Dir(p), p) && !overlap(c.appRoot, p)
}
func (c *Catalog) validate(s Snapshot) error {
	if s.Version != 1 || s.Projects == nil || len(s.Projects) > MaxProjects {
		return fmt.Errorf("unsupported or invalid project catalog")
	}
	if s.ManagedRoot != "" && !c.validRoot(s.ManagedRoot) {
		return fmt.Errorf("invalid managed storage root")
	}
	ids := map[string]bool{}
	active := s.Active == ""
	for i, p := range s.Projects {
		if !validID(p.ID) || !validName(p.Name) || !c.validRoot(p.Root) || ids[p.ID] {
			return fmt.Errorf("invalid project record")
		}
		if s.ManagedRoot != "" && overlap(s.ManagedRoot, p.Root) {
			return fmt.Errorf("managed storage overlaps a registered project")
		}
		ids[p.ID] = true
		if p.ID == s.Active {
			active = true
		}
		for _, q := range s.Projects[:i] {
			if overlap(p.Root, q.Root) {
				return fmt.Errorf("overlapping project directories")
			}
		}
	}
	if !active {
		return fmt.Errorf("active project not found")
	}
	return nil
}
func clone(s Snapshot) Snapshot       { s.Projects = slices.Clone(s.Projects); return s }
func (c *Catalog) Snapshot() Snapshot { c.mu.Lock(); defer c.mu.Unlock(); return clone(c.data) }
func (c *Catalog) save(s Snapshot) error {
	if c.failed {
		return fmt.Errorf("catalog write previously failed; reopen before editing")
	}
	if err := c.validate(s); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if len(b) > maxCatalog {
		return fmt.Errorf("catalog size limit")
	}
	// Only the fixed, gateway-owned temporary file is cleaned up. A failed
	// replacement may be ambiguous; freeze this controller until it is reopened.
	tmp := filepath.Join(c.dir, "projects.tmp")
	if err = os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	ce := f.Close()
	if err == nil {
		err = ce
	}
	if err == nil {
		err = durable.ReplaceFile(tmp, filepath.Join(c.dir, "projects.json"))
		if err == nil {
			err = durable.SyncDir(c.dir)
		}
	}
	if err != nil {
		c.failed = true
		return fmt.Errorf("catalog commit failed: %w", err)
	}
	c.data = s
	return nil
}
func (c *Catalog) checkNew(name, p string) error {
	if !validName(name) {
		return fmt.Errorf("invalid project name")
	}
	if !c.validRoot(p) {
		return fmt.Errorf("project must be outside application directory and not a drive root")
	}
	if c.data.ManagedRoot != "" && overlap(c.data.ManagedRoot, p) {
		return fmt.Errorf("project directory overlaps managed storage")
	}
	if len(c.data.Projects) >= MaxProjects {
		return fmt.Errorf("project count limit")
	}
	if c.failed {
		return fmt.Errorf("catalog unavailable for edits")
	}
	for _, q := range c.data.Projects {
		if overlap(p, q.Root) {
			return fmt.Errorf("project directory overlaps an existing project")
		}
	}
	return nil
}
func (c *Catalog) add(name, p string) (Project, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return Project{}, err
	}
	v := Project{ID: hex.EncodeToString(id[:]), Name: name, Root: p}
	s := clone(c.data)
	s.Projects = append(s.Projects, v)
	if s.Active == "" {
		s.Active = v.ID
	}
	return v, c.save(s)
}

// Register does not create any file in a pre-existing project.
func (c *Catalog) Register(name, path string) (Project, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, err := canonicalDir(path)
	if err != nil {
		return Project{}, err
	}
	if err = c.checkNew(name, p); err != nil {
		return Project{}, err
	}
	return c.add(name, p)
}

// Create creates only a new, previously nonexistent directory. On partial
// failure we preserve it rather than recursively deleting possible user data.
func (c *Catalog) Create(name, path string) (Project, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !localAbsolute(path) {
		return Project{}, fmt.Errorf("absolute local project path required")
	}
	path = filepath.Clean(path)
	if same(filepath.Dir(path), path) {
		return Project{}, fmt.Errorf("drive root forbidden")
	}
	parent, err := canonicalDir(filepath.Dir(path))
	if err != nil {
		return Project{}, err
	}
	p := filepath.Join(parent, filepath.Base(path))
	if err = c.checkNew(name, p); err != nil {
		return Project{}, err
	}
	if err = os.Mkdir(p, 0700); err != nil {
		return Project{}, err
	}
	r, err := openRoot(p)
	if err != nil {
		return Project{}, fmt.Errorf("new directory preserved: %w", err)
	}
	defer r.Close()
	for _, d := range []string{"input", "src", "docs", "build", "output", ".gateway"} {
		if err = r.Mkdir(d, 0700); err != nil {
			return Project{}, fmt.Errorf("partial project preserved at %s: %w", p, err)
		}
	}
	v, err := c.add(name, p)
	if err != nil {
		return Project{}, fmt.Errorf("new project directory preserved at %s: %w", p, err)
	}
	return v, nil
}
func (c *Catalog) Select(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := clone(c.data)
	if id != "" {
		p, err := find(s, id)
		if err != nil {
			return err
		}
		r, err := openRoot(p.Root)
		if err != nil {
			return err
		}
		r.Close()
	}
	s.Active = id
	return c.save(s)
}

// Unregister removes only the catalog entry, never the project directory.
func (c *Catalog) Unregister(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := clone(c.data)
	if _, err := find(s, id); err != nil {
		return err
	}
	s.Projects = slices.DeleteFunc(s.Projects, func(p Project) bool { return p.ID == id })
	if s.Active == id {
		s.Active = ""
	}
	return c.save(s)
}
func find(s Snapshot, id string) (Project, error) {
	for _, p := range s.Projects {
		if p.ID == id {
			return p, nil
		}
	}
	return Project{}, fmt.Errorf("unknown project ID")
}
func (c *Catalog) Project(id string) (Project, error) { return find(c.Snapshot(), id) }

// Resolve the registered path again, refuse substituted symlinks, and use
// os.Root for all subsequent relative operations (not a Hermes sandbox).
func openRoot(p string) (*os.Root, error) {
	q, err := canonicalDir(p)
	if err != nil {
		return nil, err
	}
	if !same(p, q) {
		return nil, fmt.Errorf("registered project path changed; re-register explicitly")
	}
	before, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(p)
	if err != nil {
		return nil, err
	}
	after, err := r.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		r.Close()
		return nil, fmt.Errorf("project directory changed during open")
	}
	return r, nil
}
func (c *Catalog) RootPath(id string) (string, error) {
	p, err := c.Project(id)
	if err != nil {
		return "", err
	}
	r, err := openRoot(p.Root)
	if err != nil {
		return "", err
	}
	r.Close()
	return p.Root, nil
}
