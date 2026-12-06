package durable

import (
	"os"
	"syscall"
)

func ReplaceFile(from, to string) error { return os.Rename(from, to) }
func SyncDir(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// LockExclusive holds a nonblocking OS lock until f is closed.
func LockExclusive(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}
