package devkit

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// IDs on the wire remain stable; only the user-facing directory names change.
var locations = stackLocations()

// Never mix legacy and new catalogues. An interrupted migration must be
// resolved by the operator; it must not silently select a different SDK.
func legacyLayout(root string) (bool, error) {
	old := false
	if _, err := os.Lstat(filepath.Join(root, "components")); err == nil {
		old = true
	} else if !os.IsNotExist(err) {
		return false, err
	}
	for _, group := range []string{"SDK", "Libraries", "Tools", "Servers", "Databases", "Testing"} {
		p := filepath.Join(root, group)
		if _, err := os.Lstat(p); err == nil {
			if old {
				return false, fmt.Errorf("mixed DevKit layouts; use a separate installation")
			}
			if err := dir(p); err != nil {
				return false, err
			}
		} else if !os.IsNotExist(err) {
			return false, err
		}
	}
	return old, nil
}

func componentDir(root, id string) (string, error) {
	if !valid(id) {
		return "", fmt.Errorf("invalid component ID")
	}
	old, err := legacyLayout(root)
	if err != nil {
		return "", err
	}
	parts := locations[id]
	if old {
		parts = []string{"components", id}
	} else if len(parts) == 0 {
		return "", fmt.Errorf("unknown component ID: %s", id)
	}
	p := root
	for _, s := range parts {
		p = filepath.Join(p, s)
		if err := dir(p); err != nil {
			return "", err
		}
	}
	return p, nil
}

func componentIDs(root string) ([]string, error) {
	old, err := legacyLayout(root)
	if err != nil {
		return nil, err
	}
	if old {
		p := filepath.Join(root, "components")
		if err := dir(p); err != nil {
			return nil, err
		}
		f, err := os.Open(p)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		entries, err := f.ReadDir(maxComponents + 1)
		if err != nil && err != io.EOF {
			return nil, err
		}
		if len(entries) > maxComponents {
			return nil, fmt.Errorf("too many SDK components")
		}
		ids := make([]string, 0, len(entries))
		for _, e := range entries {
			if !e.IsDir() || !valid(e.Name()) {
				return nil, fmt.Errorf("invalid component directory")
			}
			ids = append(ids, e.Name())
		}
		return ids, nil
	}
	ids := make([]string, 0, len(locations))
	for id, parts := range locations {
		p := root
		present := true
		for _, s := range parts {
			p = filepath.Join(p, s)
			err := dir(p)
			if os.IsNotExist(err) {
				present = false
				break
			}
			if err != nil {
				return nil, err
			}
		}
		if present {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// State paths are created on demand, so a fresh distribution contains no
// empty cache, registry or temporary directories. Legacy installs keep their
// existing lock and retained workspaces.
func statePath(root, name string) (string, error) {
	old, err := legacyLayout(root)
	if err != nil {
		return "", err
	}
	if old {
		return filepath.Join(root, name), nil
	}
	parts := []string{"Data", "Registry"}
	if name == "builds" {
		parts = []string{"Data", "Temp"}
	}
	p := root
	for _, s := range parts {
		p = filepath.Join(p, s)
		if err := os.Mkdir(p, 0700); err != nil && !os.IsExist(err) {
			return "", err
		}
		if err := dir(p); err != nil {
			return "", err
		}
	}
	if name == "builds" {
		name = "Builds"
	}
	return filepath.Join(p, name), nil
}

// DisplayName preserves the stable protocol ID while presenting the canonical
// component name to the operator. Legacy unknown IDs remain readable.
func DisplayName(id string) string {
	if p := locations[id]; len(p) > 0 {
		return p[len(p)-1]
	}
	return id
}
