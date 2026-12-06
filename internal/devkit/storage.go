package devkit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// Installed component versions are permanent directories, never cache objects.
// A legacy packed descriptor must not be silently selected or materialized.
func directoryPath(root, id, ver string) (string, error) {
	if !valid(ver) {
		return "", fmt.Errorf("invalid version")
	}
	base, e := componentDir(root, id)
	if e != nil {
		return "", e
	}
	if _, e = os.Lstat(filepath.Join(base, ver+".pack.json")); e == nil {
		return "", fmt.Errorf("packed SDK unsupported; deploy directory-based DevKit 0.6.0 in a separate directory")
	} else if !os.IsNotExist(e) {
		return "", e
	}
	p := filepath.Join(base, ver)
	return p, dir(p)
}
func declaredManifest(root, id, ver string) (Manifest, error) {
	p, e := directoryPath(root, id, ver)
	if e != nil {
		return Manifest{}, e
	}
	m, _, e := manifestAt(root, id, ver, p)
	return m, e
}
func verifiedPath(ctx context.Context, root, id, ver string, _, _ bool) (Manifest, string, error) {
	p, e := directoryPath(root, id, ver)
	if e != nil {
		return Manifest{}, "", e
	}
	m, e := verifyAt(ctx, root, id, ver, p)
	return m, p, e
}
