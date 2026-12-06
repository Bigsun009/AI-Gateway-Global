package devkit

import (
	"fmt"
	"io"
	"os"
)

// Workspace limit is shared by all artifact-producing operations. Caller holds build.lock.
func newWorkspace(root string) (string, error) {
	parent, e := statePath(root, "builds")
	if e != nil {
		return "", e
	}
	if e = os.Mkdir(parent, 0700); e != nil && !os.IsExist(e) {
		return "", e
	}
	if e = dir(parent); e != nil {
		return "", e
	}
	f, e := os.Open(parent)
	if e != nil {
		return "", e
	}
	entries, e := f.ReadDir(3)
	f.Close()
	if e != nil && e != io.EOF {
		return "", e
	}
	if len(entries) >= 3 {
		return "", fmt.Errorf("three retained build workspaces; inspect and remove obsolete ones while stopped")
	}
	work, e := os.MkdirTemp(parent, "build-")
	if e != nil {
		return "", e
	}
	return work, nil
}
