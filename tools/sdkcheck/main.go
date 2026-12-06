// sdkcheck reconstructs the exact user-provided Fairy vendor tree without
// network requests. Run with GO111MODULE=off before compiling the application.
package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

const expected = "c27394c2a69b57714c2da2f0e214117fd03ed6a0044312efb2562dd00ac88fec"
const fileCount = 283

func verify(root string) error {
	hash := sha256.New()
	n := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("nonregular SDK file: %s", p)
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		ce := f.Close()
		if err != nil {
			return err
		}
		if ce != nil {
			return ce
		}
		fmt.Fprintf(hash, "%x  %s\n", h.Sum(nil), filepath.ToSlash(rel))
		n++
		return nil
	})
	if err != nil {
		return err
	}
	got := fmt.Sprintf("%x", hash.Sum(nil))
	if n != fileCount || got != expected {
		return fmt.Errorf("SDK mismatch: %d files, digest %s (expected %d / %s)", n, got, fileCount, expected)
	}
	return nil
}
func stage(src, dst string) error {
	if _, err := os.Lstat(dst); err == nil {
		return verify(dst)
	} else if !os.IsNotExist(err) {
		return err
	}
	if src == "" {
		return fmt.Errorf("vendor absent: set FAIRY_SDK to the directory containing the supplied SDK vendor/ tree")
	}
	from := filepath.Join(src, "vendor")
	if err := verify(from); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dst), ".fairy-vendor-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	err = filepath.WalkDir(from, func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		rel, e := filepath.Rel(from, p)
		if e != nil {
			return e
		}
		target := filepath.Join(tmp, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("nonregular SDK file")
		}
		f, e := os.Open(p)
		if e != nil {
			return e
		}
		defer f.Close()
		o, e := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if e != nil {
			return e
		}
		_, e = io.Copy(o, f)
		ce := o.Close()
		if e != nil {
			return e
		}
		return ce
	})
	if err != nil {
		return err
	}
	if err = verify(tmp); err != nil {
		return err
	}
	if _, err = os.Lstat(dst); err == nil {
		return fmt.Errorf("vendor appeared during staging; no overwrite")
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.Rename(tmp, dst)
}
func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "sdkcheck SDK_ROOT VENDOR_DIR")
		os.Exit(2)
	}
	if err := stage(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Fairy SDK verified: 283 files")
}
