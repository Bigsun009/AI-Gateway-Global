package modelinspect

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const MaxDirectoryModels = 128
const maxDirectoryObjects = 8192
const maxDirectoryDepth = 16

type Candidate struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Format string `json:"format"`
}
type DirectoryCatalog struct {
	Root       string      `json:"root"`
	Candidates []Candidate `json:"candidates"`
	Visited    int         `json:"visited"`
	Skipped    int         `json:"skipped"`
	Truncated  bool        `json:"truncated"`
}

func ValidateModelDirectory(path string) error {
	if e := ValidateLocalFilePath(path); e != nil {
		return e
	}
	for p := path; ; p = filepath.Dir(p) {
		st, e := os.Lstat(p)
		if e != nil {
			return e
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("небезопасный каталог: %s", p)
		}
		if e = rejectReparsePoint(p); e != nil {
			return e
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return nil
}

// DiscoverDirectory only inventories names and sizes. It never follows links,
// reads weights, runs a runtime, or interprets a filename as identification.
func DiscoverDirectory(ctx context.Context, root string) (DirectoryCatalog, error) {
	r := DirectoryCatalog{Root: root, Candidates: []Candidate{}}
	if e := ValidateModelDirectory(root); e != nil {
		return r, e
	}
	var walk func(string, int) error
	walk = func(path string, depth int) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		if depth > maxDirectoryDepth {
			r.Truncated = true
			return nil
		}
		if e := ValidateModelDirectory(path); e != nil {
			r.Skipped++
			return nil
		}
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		defer f.Close()
		for {
			if e := ctx.Err(); e != nil {
				return e
			}
			entries, err := f.ReadDir(64)
			for _, d := range entries {
				if e := ctx.Err(); e != nil {
					return e
				}
				if r.Visited >= maxDirectoryObjects || len(r.Candidates) >= MaxDirectoryModels {
					r.Truncated = true
					return nil
				}
				r.Visited++
				p := filepath.Join(path, d.Name())
				if len(p) > 4096 {
					r.Skipped++
					continue
				}
				st, e := os.Lstat(p)
				if e != nil || st.Mode()&os.ModeSymlink != 0 {
					r.Skipped++
					continue
				}
				if rejectReparsePoint(p) != nil {
					r.Skipped++
					continue
				}
				if st.IsDir() {
					if e := walk(p, depth+1); e != nil {
						return e
					}
					continue
				}
				if !st.Mode().IsRegular() {
					r.Skipped++
					continue
				}
				ext := strings.ToLower(filepath.Ext(p))
				switch ext {
				case ".gguf", ".omodel", ".onnx", ".safetensors", ".pt", ".pth", ".bin", ".nemo":
					r.Candidates = append(r.Candidates, Candidate{p, st.Size(), ext})
				}
			}
			if err != nil {
				if err == io.EOF {
					break
				}
				return err
			}
		}
		return nil
	}
	e := walk(root, 0)
	sort.Slice(r.Candidates, func(i, j int) bool { return r.Candidates[i].Path < r.Candidates[j].Path })
	return r, e
}
