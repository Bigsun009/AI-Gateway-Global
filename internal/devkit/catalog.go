// Package devkit is the shared, agent-independent SDK catalogue. A component
// has an immutable version directory and an explicit active selector. Inventory
// never executes SDK files, installs software, or grants execution permission.
package devkit

import (
	"aigateway/internal/durable"
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const Version = "0.6.0"
const Contract = 1
const maxComponents = 64
const maxFiles = 50000
const maxManifest = 8 << 20

var token = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

func valid(s string) bool {
	return token.MatchString(s) && !strings.HasSuffix(s, ".") && s != "." && s != ".."
}

type Component struct {
	ID       string `json:"id"`
	Version  string `json:"version"`
	Kind     string `json:"kind"`
	Platform string `json:"platform"`
	Entry    string `json:"entry"`
	State    string `json:"state"`
}
type Manifest struct {
	Schema   int    `json:"schema"`
	ID       string `json:"id"`
	Version  string `json:"version"`
	Kind     string `json:"kind"`
	Platform string `json:"platform"`
	Entry    string `json:"entry"`
	Files    int    `json:"files"`
	SHA256   string `json:"file_list_sha256"`
}
type Report struct {
	Contract         uint32          `json:"contract"`
	DevKitVersion    string          `json:"devkit_version"`
	Components       []Component     `json:"components"`
	ExecutionEnabled bool            `json:"execution_enabled"`
	Registry         *RegistryReport `json:"stack_registry,omitempty"` // Core-side; AGP v1 wire unchanged
}

func dir(p string) error {
	s, e := os.Lstat(p)
	if e != nil {
		return e
	}
	if !s.IsDir() || s.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("invalid component directory")
	}
	return nil
}
func regular(p string) error {
	s, e := os.Lstat(p)
	if e != nil {
		return e
	}
	if !s.Mode().IsRegular() {
		return fmt.Errorf("invalid component file")
	}
	return nil
}
func read(p string, n int64) ([]byte, error) {
	if e := regular(p); e != nil {
		return nil, e
	}
	f, e := os.Open(p)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, n+1))
	if int64(len(b)) > n {
		return nil, fmt.Errorf("component metadata too large")
	}
	return b, e
}
func safeRel(s string) bool {
	return fs.ValidPath(s) && s != "." && !strings.ContainsAny(s, `\:`) && len(s) <= 4096
}
func digest(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && s == strings.ToLower(s)
}
func manifest(root, id, ver string) (Manifest, string, error) {
	return manifestAt(root, id, ver, "")
}
func manifestAt(root, id, ver, actual string) (Manifest, string, error) {
	var m Manifest
	if !valid(id) || !valid(ver) {
		return m, "", fmt.Errorf("invalid component identity")
	}
	if e := dir(root); e != nil {
		return m, "", e
	}
	base, e := componentDir(root, id)
	if e != nil {
		return m, "", e
	}
	p := filepath.Join(base, ver)
	if actual != "" {
		p = actual
	}
	if e := dir(p); e != nil {
		return m, p, e
	}
	b, e := read(filepath.Join(p, "manifest.json"), 16384)
	if e != nil {
		return m, p, e
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if e = dec.Decode(&m); e != nil {
		return m, p, e
	}
	if dec.Decode(new(any)) != io.EOF {
		return m, p, fmt.Errorf("trailing manifest data")
	}
	if m.Schema != 1 || m.ID != id || m.Version != ver || !valid(m.Kind) || m.Platform != "windows-amd64" || !safeRel(m.Entry) || m.Files < 1 || m.Files > maxFiles || !digest(m.SHA256) {
		return m, p, fmt.Errorf("invalid component manifest")
	}
	q := p
	parts := strings.Split(m.Entry, "/")
	for i, v := range parts {
		q = filepath.Join(q, v)
		if i < len(parts)-1 {
			if e = dir(q); e != nil {
				return m, p, e
			}
		} else if e = regular(q); e != nil {
			return m, p, e
		}
	}
	return m, p, nil
}
func Inventory(root string) (Report, error) {
	return inventory(context.Background(), root)
}

func inventory(ctx context.Context, root string) (Report, error) {
	r := Report{Contract: Contract, DevKitVersion: Version, Components: []Component{}}
	if e := dir(root); e != nil {
		return r, e
	}
	ids, e := componentIDs(root)
	if e != nil {
		return r, e
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		p, e := componentDir(root, id)
		if e != nil {
			return r, e
		}
		b, e := read(filepath.Join(p, "active.txt"), 128)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return r, e
		}
		ver := strings.TrimSpace(string(b))
		m, e := declaredManifest(root, id, ver)
		if e != nil {
			return r, fmt.Errorf("%s: %w", id, e)
		}
		r.Components = append(r.Components, Component{m.ID, m.Version, m.Kind, m.Platform, m.Entry, "declared_present_unverified"})
	}
	sort.Slice(r.Components, func(i, j int) bool { return r.Components[i].ID < r.Components[j].ID })
	return r, nil
}

// Verify confirms the exact regular-file set and hashes against the local
// manifest. This is integrity, not publisher authentication or runtime qualification.
func Verify(ctx context.Context, root, id, ver string) (Manifest, error) {
	m, _, e := verifiedPath(ctx, root, id, ver, true, false)
	return m, e
}

func verifyAt(ctx context.Context, root, id, ver, p string) (Manifest, error) {
	m, p, e := manifestAt(root, id, ver, p)
	if e != nil {
		return m, e
	}
	b, e := read(filepath.Join(p, "files.sha256"), maxManifest)
	if e != nil {
		return m, e
	}
	if fmt.Sprintf("%x", sha256.Sum256(b)) != m.SHA256 {
		return m, fmt.Errorf("file list digest mismatch")
	}
	expected := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	sc.Buffer(make([]byte, 4096), 8192)
	for sc.Scan() {
		line := sc.Text()
		if len(line) < 67 || line[64:66] != "  " || !digest(line[:64]) || !safeRel(line[66:]) {
			return m, fmt.Errorf("invalid file list")
		}
		name := line[66:]
		if name == "manifest.json" || name == "files.sha256" || expected[name] != "" || len(expected) >= maxFiles {
			return m, fmt.Errorf("invalid duplicate or excess file")
		}
		expected[name] = line[:64]
	}
	if e = sc.Err(); e != nil {
		return m, e
	}
	if len(expected) != m.Files || expected[m.Entry] == "" {
		return m, fmt.Errorf("file list count or entry mismatch")
	}
	buf := make([]byte, 1<<20)
	count := 0
	var total uint64
	e = filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e := ctx.Err(); e != nil {
			return e
		}
		count++
		if count > maxFiles*2 {
			return fmt.Errorf("too many directory entries")
		}
		if d.IsDir() {
			return dir(path)
		}
		rel, e := filepath.Rel(p, path)
		if e != nil {
			return e
		}
		rel = filepath.ToSlash(rel)
		if e = regular(path); e != nil {
			return e
		}
		if rel == "manifest.json" || rel == "files.sha256" {
			return nil
		}
		want, ok := expected[rel]
		if !ok {
			return fmt.Errorf("unexpected SDK file: %s", rel)
		}
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		defer f.Close()
		h := sha256.New()
		for {
			if e = ctx.Err(); e != nil {
				return e
			}
			n, er := f.Read(buf)
			if n > 0 {
				total += uint64(n)
				if total > 64<<30 {
					return fmt.Errorf("component read budget exceeded")
				}
				h.Write(buf[:n])
			}
			if er == io.EOF {
				break
			}
			if er != nil {
				return er
			}
		}
		if hex.EncodeToString(h.Sum(nil)) != want {
			return fmt.Errorf("SDK file digest mismatch: %s", rel)
		}
		delete(expected, rel)
		return nil
	})
	if e != nil {
		return m, e
	}
	if len(expected) != 0 {
		return m, fmt.Errorf("missing SDK files")
	}
	return m, nil
}

// Activate is an explicit local operator action after integrity verification.
// Old versions remain intact. No agent or remote API exposes this mutation.
func Activate(ctx context.Context, root, id, ver string) (err error) {
	if e := dir(root); e != nil {
		return e
	}
	lock, e := statePath(root, "build.lock")
	if e != nil {
		return e
	}
	if e := os.Mkdir(lock, 0700); e != nil {
		return fmt.Errorf("DevKit busy or recovery required: %w", e)
	}
	defer func() {
		if e := os.Remove(lock); e != nil && err == nil {
			err = e
		}
	}()

	if _, e := Verify(ctx, root, id, ver); e != nil {
		return e
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	p, e := componentDir(root, id)
	if e != nil {
		return e
	}
	dst := filepath.Join(p, "active.txt")
	if e := regular(dst); e != nil && !os.IsNotExist(e) {
		return e
	}
	f, e := os.CreateTemp(p, ".active-")
	if e != nil {
		return e
	}
	name := f.Name()
	defer os.Remove(name)
	_, e = f.WriteString(ver + "\n")
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	if e = durable.ReplaceFile(name, dst); e != nil {
		return e
	}
	return durable.SyncDir(p)
}

// ActivePath checks current content before returning the entry path. The path
// is not an execution token and must not be used as evidence of future integrity.
func ActivePath(ctx context.Context, root, id string) (string, error) {
	return activePath(ctx, root, id, true)
}

// Only callers holding the persistent build.lock may use expose=false.
func activePath(ctx context.Context, root, id string, expose bool) (string, error) {
	p, e := componentDir(root, id)
	if e != nil {
		return "", e
	}
	b, e := read(filepath.Join(p, "active.txt"), 128)
	if e != nil {
		return "", e
	}
	ver := strings.TrimSpace(string(b))
	m, actual, e := verifiedPath(ctx, root, id, ver, false, expose)
	if e != nil {
		return "", e
	}
	return filepath.Join(actual, filepath.FromSlash(m.Entry)), nil
}
