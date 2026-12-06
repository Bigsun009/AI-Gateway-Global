package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Scope pins the root handle for one task. It is not a sandbox for external
// programs. Caller serializes all access and closes it on revocation.
type Scope struct {
	root     *os.Root
	managed  *managedSpace
	output   *os.Root
	result   *os.Root
	task     string
	writable bool
}

func (c *Catalog) OpenScope(id, task string, writable bool) (*Scope, error) {
	if !validID(task) {
		return nil, fmt.Errorf("invalid task ID")
	}
	c.mu.Lock()
	if c.failed {
		c.mu.Unlock()
		return nil, fmt.Errorf("catalog write previously failed; reopen before granting access")
	}
	snapshot := clone(c.data)
	c.mu.Unlock()
	p, err := find(snapshot, id)
	if err != nil {
		return nil, err
	}
	r, err := openRoot(p.Root)
	if err != nil {
		return nil, err
	}
	s := &Scope{root: r, task: task, writable: writable}
	if snapshot.ManagedRoot != "" {
		s.managed, err = openManaged(snapshot.ManagedRoot, id, true)
		if err != nil {
			s.Close()
			return nil, fmt.Errorf("managed storage unavailable: %w", err)
		}
	}
	// Only an existing normal output directory can be used, never a link.
	if writable {
		parent, folder := s.outputParent()
		s.output, err = childDir(parent, folder)
		if err != nil {
			s.Close()
			return nil, fmt.Errorf("writable scope requires a regular output directory: %w", err)
		}
	}
	return s, nil
}
func childDir(r *os.Root, name string) (*os.Root, error) {
	before, e := r.Lstat(name)
	if e != nil {
		return nil, e
	}
	if !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("directory link or non-directory rejected")
	}
	child, e := r.OpenRoot(name)
	if e != nil {
		return nil, e
	}
	after, e := child.Stat(".")
	if e != nil || !os.SameFile(before, after) {
		child.Close()
		return nil, fmt.Errorf("directory changed")
	}
	return child, nil
}
func (s *Scope) Close() {
	if s.result != nil {
		s.result.Close()
	}
	if s.output != nil {
		s.output.Close()
	}
	if s.managed != nil {
		s.managed.close()
	}
	s.root.Close()
}

// Hidden files and directories are unavailable to agent tools. This is an
// additional filter, not a guarantee that ordinary files contain no secrets.
func agentPath(p string) (string, error) {
	v, e := relative(p)
	if e != nil {
		return "", e
	}
	if p != "." {
		for _, part := range strings.Split(p, "/") {
			if strings.HasPrefix(part, ".") {
				return "", fmt.Errorf("hidden paths are unavailable")
			}
		}
	}
	return v, nil
}

// Walk a bounded number of normal directory components using pinned handles.
// A symlink (even one pointing inside the project) is not accepted.
func agentDir(root *os.Root, rel string) (*os.Root, func(), error) {
	if _, err := agentPath(rel); err != nil {
		return nil, nil, err
	}
	if rel == "." {
		return root, func() {}, nil
	}
	parts := strings.Split(rel, "/")
	if len(parts) > 64 {
		return nil, nil, fmt.Errorf("directory depth limit")
	}
	cur := root
	for _, part := range parts {
		v, err := relative(part)
		if err != nil {
			if cur != root {
				cur.Close()
			}
			return nil, nil, err
		}
		next, err := childDir(cur, v)
		if cur != root {
			cur.Close()
		}
		if err != nil {
			return nil, nil, err
		}
		cur = next
	}
	return cur, func() { cur.Close() }, nil
}
func (s *Scope) List(p string) (Directory, error) {
	root, rel, err := s.readRoot(p)
	if err != nil {
		return Directory{}, err
	}
	r, close, err := agentDir(root, rel)
	if err != nil {
		return Directory{}, err
	}
	defer close()
	d, err := listRoot(r, ".", p)
	if err != nil {
		return d, err
	}
	visible := d.Entries[:0]
	for _, x := range d.Entries {
		if p == managedPrefix && s.managed != nil && x.Name != "Attachments" && x.Name != "Results" {
			continue
		}
		if !strings.HasPrefix(x.Name, ".") && x.Kind != "other" && !(p == "." && s.managed != nil && strings.EqualFold(x.Name, managedPrefix)) {
			visible = append(visible, x)
		}
	}
	if p == "." && s.managed != nil {
		if len(visible) >= MaxEntries {
			visible = visible[:MaxEntries-1]
			d.Truncated = true
		}
		visible = append([]Entry{{Name: managedPrefix, Kind: "directory"}}, visible...)
	}
	d.Entries = visible
	return d, nil
}
func (s *Scope) Read(p string) (string, error) {
	root, rel, e := s.readRoot(p)
	if e != nil {
		return "", e
	}
	v, e := agentPath(rel)
	if e != nil {
		return "", e
	}
	if rel == "." {
		return "", fmt.Errorf("file required")
	}
	parent, name := filepath.ToSlash(filepath.Dir(v)), filepath.Base(v)
	r, close, e := agentDir(root, parent)
	if e != nil {
		return "", e
	}
	defer close()
	return previewRootNoLink(r, name)
}

const MaxOutput = 64 << 10

// WriteNew never overwrites an existing file. Only a verified staged result
// is published. A process crash may leave an unpublished hidden staging file.
func (s *Scope) WriteNew(name, content string) (string, error) {
	if !s.writable || s.output == nil {
		return "", fmt.Errorf("write permission not granted")
	}
	if e := normalFilename(name); e != nil {
		return "", e
	}
	if len(content) > MaxOutput || !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return "", fmt.Errorf("invalid or oversized UTF-8 output")
	}
	dir := "gateway-" + s.task
	// Create exclusively once. On later calls the directory must match the
	// original handle; never follow a replaced path to another directory.
	if e := s.checkOutput(); e != nil {
		return "", e
	}
	if s.result == nil {
		if e := s.output.Mkdir(dir, 0700); e != nil {
			return "", e
		}
		r, e := childDir(s.output, dir)
		if e != nil {
			return "", e
		}
		s.result = r
	}
	if e := stillChild(s.output, dir, s.result); e != nil {
		return "", e
	}
	check := func() error {
		if e := s.checkOutput(); e != nil {
			return e
		}
		return stillChild(s.output, dir, s.result)
	}
	if e := publishVerified(context.Background(), s.result, name, strings.NewReader(content), int64(len(content)), check); e != nil {
		return "", e
	}
	if s.managed != nil {
		return managedPrefix + "/Results/" + dir + "/" + name, nil
	}
	return "output/" + dir + "/" + name, nil
}

func (s *Scope) outputParent() (*os.Root, string) {
	if s.managed != nil {
		return s.managed.project, "Results"
	}
	return s.root, "output"
}
func (s *Scope) checkOutput() error {
	if s.managed != nil {
		if e := s.managed.check(); e != nil {
			return e
		}
	}
	parent, folder := s.outputParent()
	return stillChild(parent, folder, s.output)
}
func (s *Scope) readRoot(p string) (*os.Root, string, error) {
	if s.managed != nil && (p == managedPrefix || strings.HasPrefix(p, managedPrefix+"/")) {
		if e := s.managed.check(); e != nil {
			return nil, "", e
		}
		if p == managedPrefix {
			return s.managed.project, ".", nil
		}
		rel := strings.TrimPrefix(p, managedPrefix+"/")
		if rel != "Attachments" && rel != "Results" && !strings.HasPrefix(rel, "Attachments/") && !strings.HasPrefix(rel, "Results/") {
			return nil, "", fmt.Errorf("managed path unavailable")
		}
		return s.managed.project, rel, nil
	}
	return s.root, p, nil
}

type StorageInfo struct {
	Mode        string `json:"mode"`
	Root        string `json:"managed_root,omitempty"`
	Results     string `json:"results_directory"`
	Attachments string `json:"attachments_path,omitempty"`
	ResultPath  string `json:"results_path"`
	Writable    bool   `json:"writable"`
	Policy      string `json:"policy"`
}

func (s *Scope) StorageInfo() (StorageInfo, error) {
	v := StorageInfo{Mode: "legacy_project", Results: "output/gateway-" + s.task, ResultPath: "output/gateway-" + s.task, Writable: s.writable, Policy: "Use Gateway file tools. This task directory is mandatory for Gateway-mediated writes; write_result accepts a single filename. Do not use partner-owned directories or infer direct filesystem permissions. Directory is created on first successful write. Gateway cannot enforce policy outside its own tools."}
	if s.managed != nil {
		if e := s.managed.check(); e != nil {
			return StorageInfo{}, e
		}
		v.Mode = "managed"
		v.Root = s.managed.path
		v.Results = filepath.Join(s.managed.path, "Projects", s.managed.id, "Results", "gateway-"+s.task)
		v.Attachments = managedPrefix + "/Attachments"
		v.ResultPath = managedPrefix + "/Results/gateway-" + s.task
	}
	return v, nil
}

func stillChild(parent *os.Root, name string, child *os.Root) error {
	a, e := parent.Lstat(name)
	if e != nil {
		return e
	}
	b, e := child.Stat(".")
	if e != nil || !a.IsDir() || !os.SameFile(a, b) {
		return fmt.Errorf("output directory changed")
	}
	return nil
}
