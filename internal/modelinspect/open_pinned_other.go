// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
//go:build !windows && !linux

package modelinspect

import (
	"os"
)

func openPinnedRead(path string) (*os.File, openedIdentity, error) {
	before, err := validateRegularLstat(path)
	if err != nil {
		return nil, openedIdentity{}, err
	}
	f, err := os.Open(path)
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
