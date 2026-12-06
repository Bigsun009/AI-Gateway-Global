package toolchain

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PackPortable appends a previously sealed distribution to a base gateway ZIP.
// This is an offline developer operation, not a downloader or an installer.
// It does not certify third-party package provenance or license compliance.
func PackPortable(ctx context.Context, base, root, out string) error {
	root, e := rootPath(root)
	if e != nil {
		return e
	}
	m, e := Verify(ctx, root)
	if e != nil {
		return e
	}
	r, e := zip.OpenReader(base)
	if e != nil {
		return e
	}
	defer r.Close()
	seen := map[string]bool{}
	hasExe, hasCfg := false, false
	if len(r.File) > 200 {
		return fmt.Errorf("base build ZIP entry limit")
	}
	var baseBytes uint64
	for _, f := range r.File {
		n := f.Name
		k := strings.ToLower(n)
		if !safeRel(n) || !f.Mode().IsRegular() || seen[k] || f.UncompressedSize64 > 256<<20 || baseBytes+f.UncompressedSize64 > 512<<20 {
			return fmt.Errorf("unsafe or oversized base entry %q", n)
		}
		seen[k] = true
		baseBytes += f.UncompressedSize64
		switch {
		case strings.HasPrefix(n, "AI-Gateway-") && strings.HasSuffix(n, ".exe") && !strings.Contains(n, "/"):
			if hasExe {
				return fmt.Errorf("multiple gateway executables")
			}
			hasExe = true
		case n == "gateway.example.cfg":
			hasCfg = true
		case strings.HasPrefix(n, "licenses/"):
		default:
			return fmt.Errorf("unexpected base build file %q", n)
		}
	}
	if !hasExe || !hasCfg {
		return fmt.Errorf("base build ZIP incomplete")
	}
	// The output may not be placed inside the input distribution.
	dst, e := filepath.Abs(out)
	if e != nil {
		return e
	}
	parent, e := filepath.EvalSymlinks(filepath.Dir(dst))
	if e != nil {
		return e
	}
	dst = filepath.Join(parent, filepath.Base(dst))
	rel, e := filepath.Rel(root, dst)
	if e == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("output inside distribution")
	}
	f, e := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	ok := false
	defer func() {
		f.Close()
		if !ok {
			_ = os.Remove(dst)
		}
	}()
	z := zip.NewWriter(f)
	defer z.Close()
	stamp := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	entry := func(name string) (io.Writer, error) {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetModTime(stamp)
		h.SetMode(0644)
		return z.CreateHeader(h)
	}
	for _, item := range r.File {
		if e = ctx.Err(); e != nil {
			return e
		}
		w, e := entry(item.Name)
		if e != nil {
			return e
		}
		src, e := item.Open()
		if e != nil {
			return e
		}
		n, e := io.Copy(w, ctxReader{ctx, io.LimitReader(src, int64(item.UncompressedSize64)+1)})
		ce := src.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
		if uint64(n) != item.UncompressedSize64 {
			return fmt.Errorf("base entry size mismatch: %s", item.Name)
		}
	}
	// Preserve empty directories as well as file contents for relocation.
	for _, dir := range m.Directories {
		if e = ctx.Err(); e != nil {
			return e
		}
		h := &zip.FileHeader{Name: "toolchains/msys2/" + dir + "/", Method: zip.Store}
		h.SetModTime(stamp)
		h.SetMode(os.ModeDir | 0755)
		if _, e = z.CreateHeader(h); e != nil {
			return e
		}
	}
	for _, item := range m.Files {
		if e = ctx.Err(); e != nil {
			return e
		}
		p := filepath.Join(root, filepath.FromSlash(item.Path))
		st, e := os.Lstat(p)
		if e != nil || !st.Mode().IsRegular() || st.Size() != item.Size {
			return fmt.Errorf("distribution changed: %s", item.Path)
		}
		src, e := os.Open(p)
		if e != nil {
			return e
		}
		w, e := entry("toolchains/msys2/" + item.Path)
		if e != nil {
			src.Close()
			return e
		}
		h := sha256.New()
		n, e := io.Copy(io.MultiWriter(w, h), ctxReader{ctx, io.LimitReader(src, item.Size+1)})
		ce := src.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
		if n != item.Size || fmt.Sprintf("%x", h.Sum(nil)) != item.SHA256 {
			return fmt.Errorf("distribution changed: %s", item.Path)
		}
	}
	// Re-serialize the verified manifest rather than trusting a changed file.
	w, e := entry("toolchains/msys2/" + ManifestName)
	if e != nil {
		return e
	}
	if e = writeManifest(w, m); e != nil {
		return e
	}
	if e = z.Close(); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	ok = true
	return nil
}
