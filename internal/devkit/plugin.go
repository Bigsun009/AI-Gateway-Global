package devkit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// The canonical folder is DevKit. Legacy paths remain readable, but two distinct
// installations require an explicit choice.
func locatePluginRoot(parent string) (root string, err error) {
	var found os.FileInfo
	for _, name := range []string{"DevKit", "AI DevKit", "devkit"} {
		p := filepath.Join(parent, name)
		info, e := os.Lstat(p)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return "", e
		}
		if e = dir(p); e != nil {
			return "", e
		}
		if found != nil {
			if os.SameFile(found, info) {
				continue
			}
			return "", fmt.Errorf("two DevKit installations; choose one")
		}
		root = p
		found = info
	}
	if found == nil {
		if e := regular(filepath.Join(parent, DistributionName)); e == nil {
			return "", fmt.Errorf("Обнаружен %s; выполните devkit-deploy SHA256 или распакуйте архив вручную", DistributionName)
		}
		return "", fmt.Errorf("DevKit plugin not installed")
	}
	return root, nil
}

func validateLocation(root string) error {
	if err := dir(root); err != nil {
		return err
	}
	// The aggregate description is advisory; per-version descriptors, hashes and
	// active selectors remain authoritative. Do not trust paths from this file.
	p := filepath.Join(root, "DevKit.json")
	if b, e := read(p, 1<<20); e == nil {
		var m struct {
			Schema   int    `json:"schema"`
			PluginID string `json:"plugin_id"`
			Version  string `json:"devkit_version"`
			Platform string `json:"platform"`
		}
		if json.Unmarshal(b, &m) != nil || m.Schema != 1 || m.PluginID != "ai-devkit" || !valid(m.Version) || m.Platform != "windows-amd64" {
			return fmt.Errorf("invalid DevKit kit description")
		}
		return nil
	} else if !os.IsNotExist(e) {
		return e
	}
	// Older unpacked kits may have no aggregate descriptor.
	for _, name := range []string{"SDK", "Libraries", "Tools", "Databases", "Testing", "components"} {
		if err := dir(filepath.Join(root, name)); err == nil {
			return nil
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	return fmt.Errorf("DevKit manifest or SDK layout not found")
}
