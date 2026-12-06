package diagnostics

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Required files for the UCRT64 portable layout. Presence and headers are not
// proof of dependency closure, provenance, licenses or successful execution.
var required = []string{
	"usr/bin/bash.exe", "usr/bin/git.exe", "usr/bin/msys-2.0.dll",
	"ucrt64/bin/gcc.exe", "ucrt64/bin/g++.exe", "ucrt64/bin/go.exe",
	"ucrt64/lib/go/bin/go.exe", "ucrt64/lib/go/VERSION", "ucrt64/bin/rustc.exe",
	"ucrt64/bin/cargo.exe", "ucrt64/bin/cmake.exe", "ucrt64/bin/ninja.exe",
	"ucrt64/bin/tesseract.exe", "ucrt64/bin/pdftotext.exe", "ucrt64/bin/pdftoppm.exe",
	"ucrt64/share/tessdata/eng.traineddata", "ucrt64/share/tessdata/rus.traineddata",
}

type Item struct {
	Path  string `json:"path"`
	State string `json:"state"`
}
type Inventory struct {
	Root  string `json:"root"`
	Ready bool   `json:"layout_ready"`
	Items []Item `json:"items"`
}

func Root(configPath, override string) (string, error) {
	if override != "" {
		if !filepath.IsAbs(override) {
			return "", fmt.Errorf("msys2_root must be absolute or empty")
		}
		return filepath.Clean(override), nil
	}
	p, err := filepath.Abs(configPath)
	if err != nil {
		return "", err
	}
	p, err = filepath.EvalSymlinks(p)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(p), "toolchains", "msys2"), nil
}

// Read only the bounded DOS and PE signature, machine and optional-header magic.
func pe64(f *os.File, size int64) bool {
	return windowsImage64(f, size, false)
}

// WindowsAMD64Executable checks the PE headers without loading the image.
func WindowsAMD64Executable(f *os.File, size int64) bool {
	return windowsImage64(f, size, true)
}

func windowsImage64(f *os.File, size int64, executable bool) bool {
	var dos [64]byte
	if _, err := f.ReadAt(dos[:], 0); err != nil || string(dos[:2]) != "MZ" {
		return false
	}
	off := int64(binary.LittleEndian.Uint32(dos[60:64]))
	if off < 64 || off > size-26 {
		return false
	}
	var h [26]byte
	if _, err := f.ReadAt(h[:], off); err != nil {
		return false
	}
	if string(h[:4]) != "PE\x00\x00" || binary.LittleEndian.Uint16(h[4:6]) != 0x8664 ||
		binary.LittleEndian.Uint16(h[20:22]) < 2 || binary.LittleEndian.Uint16(h[24:26]) != 0x20b {
		return false
	}
	const imageExecutable = 0x0002
	const imageDLL = 0x2000
	flags := binary.LittleEndian.Uint16(h[22:24])
	return !executable || flags&(imageExecutable|imageDLL) == imageExecutable
}
func inspect(root, rel string) string {
	p, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		if os.IsNotExist(err) {
			return "missing"
		}
		return "unreadable"
	}
	inside, err := filepath.Rel(root, p)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return "outside_root"
	}
	st, err := os.Stat(p)
	if err != nil {
		return "unreadable"
	}
	if !st.Mode().IsRegular() || st.Size() == 0 {
		return "invalid_file"
	}
	if strings.HasSuffix(rel, ".exe") || strings.HasSuffix(rel, ".dll") {
		f, err := os.Open(p)
		if err != nil {
			return "unreadable"
		}
		defer f.Close()
		if !pe64(f, st.Size()) {
			return "invalid_pe64"
		}
	}
	return "present"
}
func CheckTools(root string) Inventory {
	v := Inventory{Root: root, Ready: true, Items: make([]Item, 0, len(required))}
	real, err := filepath.EvalSymlinks(root)
	if err != nil || !filepath.IsAbs(root) {
		real = ""
	}
	for _, rel := range required {
		state := "root_unavailable"
		if real != "" {
			state = inspect(real, rel)
		}
		v.Items = append(v.Items, Item{Path: rel, State: state})
		if state != "present" {
			v.Ready = false
		}
	}
	return v
}
