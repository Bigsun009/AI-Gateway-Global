package devkit

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const webMaxFiles = 2048
const webMaxBytes = 128 << 20
const webMaxEntries = 4096

type WebReport struct {
	Artifact  string `json:"artifact,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Files     int    `json:"files"`
	Bytes     int64  `json:"bytes"`
	SHA256    string `json:"sha256,omitempty"`
}
type webFile struct {
	name string
	info os.FileInfo
}

// Package only an explicitly selected, finished static-site directory. No
// scripts, dependency resolution, deployment, or server execution. Do not
// traverse links or silently include arbitrary project files.
func webName(s string) bool {
	if s == "" || strings.HasPrefix(s, ".") || strings.HasSuffix(s, ".") || strings.HasSuffix(s, " ") || strings.ContainsAny(s, `\:<>|?*"`) {
		return false
	}
	for _, c := range s {
		if c < 32 {
			return false
		}
	}
	base := strings.ToUpper(strings.Split(s, ".")[0])
	switch base {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return false
	}
	return true
}
func webAsset(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".html", ".htm", ".css", ".js", ".mjs", ".json", ".webmanifest", ".svg", ".png", ".jpg", ".jpeg", ".webp", ".avif", ".gif", ".ico", ".woff", ".woff2", ".ttf", ".otf", ".txt", ".xml", ".wasm", ".pdf", ".mp4", ".webm", ".mp3", ".ogg":
		return true
	}
	return false
}
func webFiles(ctx context.Context, r *os.Root) ([]webFile, int64, error) {
	var out []webFile
	var total int64
	entries := 0
	seen := map[string]bool{}
	index := false
	var walk func(string, int) error
	walk = func(path string, depth int) error {
		if depth > 16 {
			return fmt.Errorf("static site depth limit")
		}
		f, e := r.Open(path)
		if e != nil {
			return e
		}
		defer f.Close()
		st, e := f.Stat()
		if e != nil || !st.IsDir() {
			return fmt.Errorf("invalid site directory")
		}
		for {
			if e := ctx.Err(); e != nil {
				return e
			}
			batch, er := f.ReadDir(64)
			for _, d := range batch {
				entries++
				if entries > webMaxEntries {
					return fmt.Errorf("static site entry limit")
				}
				name := d.Name()
				if !webName(name) || strings.EqualFold(name, "node_modules") || strings.EqualFold(name, "vendor") {
					return fmt.Errorf("unsupported site entry: %s", name)
				}
				p := filepath.ToSlash(filepath.Join(path, name))
				if len(p) > 1024 {
					return fmt.Errorf("site path limit")
				}
				key := strings.ToLower(p)
				if seen[key] {
					return fmt.Errorf("case-colliding site entry")
				}
				seen[key] = true
				info, e := r.Lstat(p)
				if e != nil {
					return e
				}
				if info.IsDir() {
					if e = walk(p, depth+1); e != nil {
						return e
					}
					continue
				}
				if !info.Mode().IsRegular() || !webAsset(name) {
					return fmt.Errorf("unsupported static asset: %s", p)
				}
				if len(out) >= webMaxFiles || info.Size() < 0 || info.Size() > webMaxBytes-total {
					return fmt.Errorf("static site file or byte limit")
				}
				total += info.Size()
				out = append(out, webFile{p, info})
				if p == "index.html" {
					index = true
				}
			}
			if er == io.EOF {
				break
			}
			if er != nil {
				return er
			}
		}
		return nil
	}
	if e := walk(".", 0); e != nil {
		return nil, 0, e
	}
	if !index {
		return nil, 0, fmt.Errorf("site root must contain index.html")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out, total, nil
}
func writeWeb(ctx context.Context, r *os.Root, files []webFile, w io.Writer) error {
	z := zip.NewWriter(w)
	buf := make([]byte, 128<<10)
	for _, a := range files {
		if e := ctx.Err(); e != nil {
			return e
		}
		e := func() error {
			st, e := r.Lstat(a.name)
			if e != nil {
				return e
			}
			if !st.Mode().IsRegular() || !os.SameFile(st, a.info) || st.Size() != a.info.Size() || !st.ModTime().Equal(a.info.ModTime()) {
				return fmt.Errorf("site asset changed: %s", a.name)
			}
			f, e := r.Open(a.name)
			if e != nil {
				return e
			}
			defer f.Close()
			st, e = f.Stat()
			if e != nil {
				return e
			}
			if !st.Mode().IsRegular() || !os.SameFile(st, a.info) || st.Size() != a.info.Size() || !st.ModTime().Equal(a.info.ModTime()) {
				return fmt.Errorf("site asset changed: %s", a.name)
			}
			h := &zip.FileHeader{Name: a.name, Method: zip.Store}
			h.SetModTime(time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC))
			h.SetMode(0644)
			dst, e := z.CreateHeader(h)
			if e != nil {
				return e
			}
			remaining := st.Size()
			for remaining > 0 {
				if e = ctx.Err(); e != nil {
					return e
				}
				n := int64(len(buf))
				if n > remaining {
					n = remaining
				}
				if _, e = io.ReadFull(f, buf[:n]); e != nil {
					return e
				}
				if _, e = dst.Write(buf[:n]); e != nil {
					return e
				}
				remaining -= n
			}
			var extra [1]byte
			if n, e := f.Read(extra[:]); n != 0 || e != io.EOF {
				return fmt.Errorf("site asset size changed")
			}
			end, e := f.Stat()
			if e != nil {
				return e
			}
			if end.Size() != st.Size() || !end.ModTime().Equal(st.ModTime()) {
				return fmt.Errorf("site asset changed during copy")
			}
			return nil
		}()
		if e != nil {
			return e
		}
	}
	return z.Close()
}
func PackageWeb(ctx context.Context, root, project string) (report WebReport, err error) {
	p, e := ProjectDirectory(root, project)
	if e != nil {
		return report, e
	}
	r, e := os.OpenRoot(p)
	if e != nil {
		return report, e
	}
	defer r.Close()
	lock, e := statePath(root, "build.lock")
	if e != nil {
		return report, e
	}
	if e = os.Mkdir(lock, 0700); e != nil {
		return report, fmt.Errorf("DevKit busy or recovery required: %w", e)
	}
	defer func() {
		if e := os.Remove(lock); e != nil && err == nil {
			err = e
			report.Artifact = ""
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	files, total, e := webFiles(ctx, r)
	if e != nil {
		return report, e
	}
	work, e := newWorkspace(root)
	if e != nil {
		return report, e
	}
	report.Workspace = work
	report.Files = len(files)
	report.Bytes = total
	name := filepath.Join(work, "Website.zip")
	f, e := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return report, e
	}
	h := sha256.New()
	e = writeWeb(ctx, r, files, io.MultiWriter(f, h))
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		_ = os.Remove(name)
		return report, e
	}
	if e = ctx.Err(); e != nil {
		_ = os.Remove(name)
		return report, e
	}
	report.Artifact = name
	report.SHA256 = fmt.Sprintf("%x", h.Sum(nil))
	return report, nil
}
