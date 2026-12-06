// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
//go:build linux

package modelinspect

import (
	"os"
	"syscall"
)

func openPinnedRead(path string) (*os.File, openedIdentity, error) {
	before, err := validateRegularLstat(path)
	if err != nil {
		return nil, openedIdentity{}, err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, openedIdentity{}, err
	}
	id, err := verifyOpenedIdentity(path, before, f)
	if err != nil {
		_ = f.Close()
		return nil, openedIdentity{}, err
	}
	return f, id, nil
}
