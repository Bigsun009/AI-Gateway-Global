package durable

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")
var moveFile = kernel.NewProc("MoveFileExW")

func extended(path string) (*uint16, error) {
	p, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(p, `\\?\`) {
		return syscall.UTF16PtrFromString(p)
	}
	if strings.HasPrefix(p, `\\`) {
		p = `\\?\UNC\` + p[2:]
	} else {
		p = `\\?\` + p
	}
	return syscall.UTF16PtrFromString(p)
}
func ReplaceFile(from, to string) error {
	a, err := extended(from)
	if err != nil {
		return err
	}
	b, err := extended(to)
	if err != nil {
		return err
	}
	// MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH; no cross-volume copy.
	r, _, err := moveFile.Call(uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(b)), 9)
	if r == 0 {
		return err
	}
	return nil
}

// Windows has no equivalent portable directory fsync. File.Sync plus
// MOVEFILE_WRITE_THROUGH is used; real NTFS power-loss testing is outstanding.
func SyncDir(string) error { return nil }

var lockFile = kernel.NewProc("LockFileEx")

// LockExclusive holds a nonblocking first-byte OS lock until f is closed.
func LockExclusive(f *os.File) error {
	var ov syscall.Overlapped
	// LOCKFILE_FAIL_IMMEDIATELY | LOCKFILE_EXCLUSIVE_LOCK, first byte.
	r, _, err := lockFile.Call(f.Fd(), 3, 0, 1, 0, uintptr(unsafe.Pointer(&ov)))
	if r == 0 {
		return err
	}
	return nil
}
