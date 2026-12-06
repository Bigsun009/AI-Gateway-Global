// Package toolchain owns offline tool validation and controlled smoke tests.
// A manifest detects drift; it does not authenticate the distribution.
package toolchain

import (
	"aigateway/internal/diagnostics"
	"aigateway/internal/parallel"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const ManifestName = "gateway-toolchain.json"
const maxManifest = 48 << 20
const maxFiles = 250000
const maxTotal int64 = 32 << 30

type File struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}
type Manifest struct {
	Version      int      `json:"version"`
	Distribution string   `json:"distribution"`
	Files        []File   `json:"files"`
	Bytes        int64    `json:"bytes"`
	Directories  []string `json:"directories"`
}

func rootPath(root string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("absolute root required")
	}
	p, e := filepath.EvalSymlinks(root)
	if e != nil {
		return "", e
	}
	st, e := os.Stat(p)
	if e != nil || !st.IsDir() {
		return "", fmt.Errorf("root unavailable")
	}
	return p, nil
}
func check(ctx context.Context) error { return ctx.Err() }

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (r ctxReader) Read(b []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.r.Read(b)
}
func safeRel(rel string) bool {
	if rel == "" || len(rel) > 1024 || !fs.ValidPath(rel) || strings.ContainsAny(rel, "\\:\x00\r\n<>\"|?*") || rel == "." {
		return false
	}
	for _, p := range strings.Split(rel, "/") {
		if strings.TrimRight(p, " .") != p || p == "" {
			return false
		}
		n := strings.ToUpper(strings.SplitN(p, ".", 2)[0])
		if n == "CON" || n == "PRN" || n == "AUX" || n == "NUL" || len(n) == 4 && (strings.HasPrefix(n, "COM") || strings.HasPrefix(n, "LPT")) && n[3] >= '1' && n[3] <= '9' {
			return false
		}
	}
	return true
}

// collect hashes bounded batches of independent files. The walking thread is
// the only owner of the manifest and the size budget; worker results are
// committed in canonical path order, irrespective of completion order.
func collect(ctx context.Context, root string) (Manifest, error) {
	m := Manifest{Version: 1, Distribution: "MSYS2-UCRT64", Files: []File{}, Directories: []string{}}
	seen := map[string]bool{}
	licenses := false
	type entry struct {
		rel, path string
		info      fs.FileInfo
	}
	const batchLimit = 32
	const batchBytes = 16 << 20
	pending := make([]entry, 0, batchLimit)
	var reserved, planned int64
	profile := parallel.New(4)
	flush := func() error {
		if len(pending) == 0 {
			return nil
		}
		results := make([]File, len(pending))
		start := time.Now()
		width := profile.Width()
		sample := len(pending) >= width*4 && planned >= 4<<20
		if !sample {
			width = 1
		}
		e := parallel.Run(ctx, width, len(pending), func(i int) error {
			v := pending[i]
			f, e := os.Open(v.path)
			if e != nil {
				return e
			}
			defer f.Close()
			before, e := f.Stat()
			if e != nil {
				return e
			}
			if !before.Mode().IsRegular() || !os.SameFile(v.info, before) || before.Size() != v.info.Size() || !before.ModTime().Equal(v.info.ModTime()) {
				return fmt.Errorf("file changed before hashing: %s", v.rel)
			}
			h := sha256.New()
			n, e := io.Copy(h, ctxReader{ctx, io.LimitReader(f, before.Size()+1)})
			if e != nil {
				return e
			}
			after, e := f.Stat()
			if e != nil {
				return e
			}
			current, e := os.Lstat(v.path)
			if e != nil {
				return e
			}
			if n != before.Size() || !before.ModTime().Equal(after.ModTime()) || after.Size() != n || !os.SameFile(before, current) || !current.ModTime().Equal(before.ModTime()) || current.Size() != n {
				return fmt.Errorf("file changed during hashing: %s", v.rel)
			}
			results[i] = File{v.rel, n, hex.EncodeToString(h.Sum(nil))}
			return nil
		})
		if e != nil {
			return e
		}
		// Only sufficiently populated batches are meaningful scaling samples.
		if sample {
			profile.Observe(planned, time.Since(start))
		}
		for _, v := range results {
			m.Bytes += v.Size
			m.Files = append(m.Files, v)
			key := strings.ToLower(v.Path)
			if v.Size > 0 && (strings.HasPrefix(key, "usr/share/licenses/") || strings.HasPrefix(key, "ucrt64/share/licenses/") || strings.HasPrefix(key, "licenses/")) {
				licenses = true
			}
		}
		clear(pending)
		pending = pending[:0]
		planned = 0
		return nil
	}
	e := filepath.WalkDir(root, func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if e = check(ctx); e != nil {
			return e
		}
		rel, e := filepath.Rel(root, p)
		if e != nil {
			return e
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if !safeRel(rel) {
			return fmt.Errorf("invalid distribution path %q", rel)
		}
		key := strings.ToLower(rel)
		if seen[key] {
			return fmt.Errorf("case-insensitive path collision: %s", rel)
		}
		seen[key] = true
		if len(seen) > maxFiles*2 {
			return fmt.Errorf("distribution entry limit")
		}
		if d.IsDir() {
			m.Directories = append(m.Directories, rel)
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("nonregular distribution entry: %s", rel)
		}
		if rel == ManifestName {
			return nil
		}
		if strings.HasPrefix(key, "home/") || strings.HasPrefix(key, "tmp/") || strings.HasPrefix(key, "var/cache/pacman/pkg/") || strings.HasPrefix(key, "var/log/") || strings.HasPrefix(key, "etc/pacman.d/gnupg/private-keys-v1.d/") || strings.HasPrefix(key, "etc/pacman.d/gnupg/openpgp-revocs.d/") {
			return fmt.Errorf("remove user/cache/log files from staging copy: %s", rel)
		}
		if len(m.Files)+len(pending) >= maxFiles {
			return fmt.Errorf("distribution file limit")
		}
		info, e := d.Info()
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() || info.Size() < 0 || info.Size() > maxTotal-reserved {
			return fmt.Errorf("distribution size limit")
		}
		if len(pending) > 0 && (len(pending) >= batchLimit || info.Size() > batchBytes-planned) {
			if e = flush(); e != nil {
				return e
			}
		}
		reserved += info.Size()
		planned += info.Size()
		pending = append(pending, entry{rel, p, info})
		return nil
	})
	if e == nil {
		e = flush()
	}
	if e != nil {
		return Manifest{}, e
	}
	if !licenses {
		return Manifest{}, fmt.Errorf("no license texts found in staging distribution")
	}
	return m, nil
}

// Seal records an already prepared, trusted, offline staging tree. It never
// installs packages or replaces a manifest. Runtime tools do not write here.
func Seal(ctx context.Context, root string) (Manifest, error) {
	p, e := rootPath(root)
	if e != nil {
		return Manifest{}, e
	}
	if !diagnostics.CheckTools(p).Ready {
		return Manifest{}, fmt.Errorf("required MSYS2 layout incomplete")
	}
	m, e := collect(ctx, p)
	if e != nil {
		return Manifest{}, e
	}
	b, e := json.MarshalIndent(m, "", " ")
	if e != nil || len(b) > maxManifest {
		return Manifest{}, fmt.Errorf("manifest too large")
	}
	path := filepath.Join(p, ManifestName)
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return Manifest{}, e
	}
	ok := false
	defer func() {
		f.Close()
		if !ok {
			_ = os.Remove(path)
		}
	}()
	if _, e = f.Write(b); e != nil {
		return Manifest{}, e
	}
	if e = f.Sync(); e != nil {
		return Manifest{}, e
	}
	if e = f.Close(); e != nil {
		return Manifest{}, e
	}
	ok = true
	return m, nil
}
func Verify(ctx context.Context, root string) (Manifest, error) {
	p, e := rootPath(root)
	if e != nil {
		return Manifest{}, e
	}
	if !diagnostics.CheckTools(p).Ready {
		return Manifest{}, fmt.Errorf("required MSYS2 layout incomplete")
	}
	path := filepath.Join(p, ManifestName)
	st, e := os.Lstat(path)
	if e != nil {
		return Manifest{}, e
	}
	if !st.Mode().IsRegular() || st.Size() > maxManifest {
		return Manifest{}, fmt.Errorf("invalid manifest file")
	}
	f, e := os.Open(path)
	if e != nil {
		return Manifest{}, e
	}
	b, e := io.ReadAll(io.LimitReader(f, maxManifest+1))
	f.Close()
	if e != nil || len(b) > maxManifest {
		return Manifest{}, fmt.Errorf("manifest unreadable or oversized")
	}
	var want Manifest
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	if e = d.Decode(&want); e != nil {
		return Manifest{}, e
	}
	var extra any
	if d.Decode(&extra) != io.EOF || want.Version != 1 || want.Distribution != "MSYS2-UCRT64" || len(want.Files) == 0 || len(want.Files) > maxFiles {
		return Manifest{}, fmt.Errorf("invalid manifest contract")
	}
	actual, e := collect(ctx, p)
	if e != nil {
		return Manifest{}, e
	}
	if actual.Bytes != want.Bytes || len(actual.Files) != len(want.Files) || !slices.Equal(actual.Directories, want.Directories) {
		return Manifest{}, fmt.Errorf("distribution contents differ from manifest")
	}
	for i, a := range actual.Files {
		if a != want.Files[i] {
			return Manifest{}, fmt.Errorf("manifest mismatch: %s", a.Path)
		}
	}
	return actual, nil
}

func writeManifest(w io.Writer, m Manifest) error {
	b, e := json.MarshalIndent(m, "", " ")
	if e != nil {
		return e
	}
	if len(b) > maxManifest {
		return fmt.Errorf("manifest too large")
	}
	_, e = w.Write(b)
	return e
}
