package devkit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"unicode"
	"unicode/utf8"
)

const (
	AgentInventory = "devkit_inventory"
	AgentComponent = "devkit_component"
	AgentVerify    = "devkit_verify"
	// ConnectionLimit bounds the projection sent over the private owner channel.
	ConnectionLimit = 512 << 10
)

type SharedVariant struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Path  string `json:"path"`
	Entry string `json:"entry"`
}

type SharedComponent struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Version  string          `json:"version"`
	State    string          `json:"state"`
	Path     string          `json:"path"`
	Entry    string          `json:"entry,omitempty"`
	Purpose  string          `json:"purpose,omitempty"`
	Variants []SharedVariant `json:"variants,omitempty"`
}

// SharedCatalog contains paths relative to DevKit and descriptive metadata.
// The bundle's commands, environment and usage text are never interpreted.
type SharedCatalog struct {
	Version    string            `json:"version"`
	Set        string            `json:"set,omitempty"`
	Platform   string            `json:"platform"`
	Index      string            `json:"index"`
	Revision   string            `json:"revision"`
	Active     int               `json:"active"`
	Components []SharedComponent `json:"components"`
}

type Connection struct {
	Root    string        `json:"root"`
	Issue   string        `json:"issue,omitempty"`
	Catalog SharedCatalog `json:"catalog"`
}

func (c Connection) AgentTools() []string {
	if c.Issue != "" || c.Catalog.Version == "" {
		return nil
	}
	out := []string{AgentInventory}
	if len(c.Catalog.Components) > 0 {
		out = append(out, AgentComponent)
	}
	if c.Catalog.Active > 0 {
		out = append(out, AgentVerify)
	}
	return out
}

func IsAgentTool(name string) bool {
	return name == AgentInventory || name == AgentComponent || name == AgentVerify
}

// InspectConnection reads the same selection used by the local commands. A
// call opens one catalogue from one root, even if the owner switches folders.
func InspectConnection(ctx context.Context) Connection {
	root, err := Location()
	if err != nil {
		return Connection{Root: root, Issue: boundMessage(err.Error())}
	}
	return inspectRoot(ctx, root)
}

// Connect validates a candidate before publishing the chosen path. An invalid
// candidate does not displace a working selection.
func Connect(ctx context.Context, path string) (Connection, error) {
	if path == "" {
		v := InspectConnection(ctx)
		return v, ctx.Err()
	}
	gatewayDir, err := Root()
	if err != nil {
		return Connection{}, err
	}
	return connectAt(ctx, gatewayDir, path)
}

func connectAt(ctx context.Context, gatewayDir, path string) (Connection, error) {
	root, err := selectedLocation(path)
	if err != nil {
		// A release can be unpacked to a container folder with DevKit inside.
		if _, invalid := cleanLocation(path); invalid != nil {
			return Connection{}, err
		}
		var nestedErr error
		root, nestedErr = selectedLocation(filepath.Join(path, "DevKit"))
		if nestedErr != nil {
			return Connection{}, err
		}
	}
	v := inspectRoot(ctx, root)
	if v.Issue != "" {
		return v, errors.New(v.Issue)
	}
	if err = ctx.Err(); err != nil {
		return Connection{}, err
	}
	return v, persistLocation(gatewayDir, root)
}

func inspectRoot(ctx context.Context, root string) Connection {
	inv, err := inventory(ctx, root)
	if err != nil {
		return Connection{Root: root, Issue: boundMessage(err.Error())}
	}
	active := make([]SharedComponent, 0, len(inv.Components))
	for _, component := range inv.Components {
		p, err := componentDir(root, component.ID)
		if err != nil {
			return Connection{Root: root, Issue: boundMessage(err.Error())}
		}
		dir, err := filepath.Rel(root, filepath.Join(p, component.Version))
		if err != nil {
			return Connection{Root: root, Issue: boundMessage(err.Error())}
		}
		active = append(active, SharedComponent{
			ID: component.ID, Name: DisplayName(component.ID), Version: component.Version,
			State: component.State, Path: filepath.ToSlash(dir),
			Entry: filepath.ToSlash(filepath.Join(dir, component.Entry)),
		})
	}
	v := SharedCatalog{
		Version: inv.DevKitVersion, Platform: "windows-amd64", Index: "legacy",
		Active: len(active), Components: active,
	}
	set, enriched, err := readCatalog(root, inv.DevKitVersion, active)
	switch {
	case err == nil:
		v.Index, v.Set, v.Components = "indexed", set, enriched
	case !os.IsNotExist(err):
		v.Index = "invalid"
	}
	raw, _ := json.Marshal(v)
	// An oversized optional index must not hide a usable installed catalogue.
	if len(raw) > ConnectionLimit-LocationLimit*2 {
		v.Index, v.Set, v.Components = "invalid", "", active
		raw, _ = json.Marshal(v)
	}
	digest := sha256.Sum256(raw)
	v.Revision = hex.EncodeToString(digest[:])
	return Connection{Root: root, Catalog: v}
}

func readCatalog(root, version string, active []SharedComponent) (string, []SharedComponent, error) {
	fs, err := os.OpenRoot(root)
	if err != nil {
		return "", nil, err
	}
	defer fs.Close()
	raw, err := registryRead(fs, "DevKit.catalog.json", 1<<20)
	if err != nil {
		return "", nil, err
	}
	var document struct {
		Schema   int    `json:"schema_version"`
		Version  string `json:"version"`
		Set      string `json:"set"`
		PathBase string `json:"path_base"`
		Platform struct {
			OS   string `json:"os"`
			Arch string `json:"architecture"`
		} `json:"platform"`
		Components []SharedComponent `json:"components"`
	}
	if json.Unmarshal(raw, &document) != nil || document.Schema != 1 || document.Version != version ||
		!valid(document.Set) || document.PathBase != "devkit_root" || document.Platform.OS != "windows" ||
		document.Platform.Arch != "x86_64" || len(document.Components) > maxComponents {
		return "", nil, fmt.Errorf("invalid DevKit catalog")
	}
	catalog := make(map[string]SharedComponent, len(active)+len(document.Components))
	for _, item := range active {
		catalog[item.ID] = item
	}
	seen := make(map[string]bool, len(document.Components))
	for _, item := range document.Components {
		if !valid(item.ID) || !valid(item.Version) || seen[item.ID] || !catalogText(item.Name, 128) ||
			!catalogText(item.Purpose, 512) || !catalogPath(item.Path) || len(item.Variants) > 16 {
			return "", nil, fmt.Errorf("invalid DevKit catalog entry")
		}
		seen[item.ID] = true
		for _, v := range item.Variants {
			if !catalogText(v.Name, 192) || !valid(v.Kind) || !catalogPath(v.Path) || !catalogPath(v.Entry) {
				return "", nil, fmt.Errorf("invalid DevKit catalog variant")
			}
		}
		if current, ok := catalog[item.ID]; ok {
			// Active selectors and per-version manifests remain authoritative.
			if item.State == "declared_active" && item.Version == current.Version && item.Path == current.Path {
				current.Name, current.Purpose, current.Variants = item.Name, item.Purpose, item.Variants
				catalog[item.ID] = current
			}
			continue
		}
		switch item.State {
		case "declared_active":
			// A stale index cannot announce a removed or inactive package.
		case "manual_tool", "distribution_archive", "source_archive_dependencies_missing", "local_installation_archive":
			if info, err := fs.Lstat(filepath.FromSlash(item.Path)); err == nil && (info.IsDir() || info.Mode().IsRegular()) {
				item.Entry = ""
				catalog[item.ID] = item
			}
		default:
			return "", nil, fmt.Errorf("unsupported DevKit catalog state")
		}
	}
	out := make([]SharedComponent, 0, len(catalog))
	for _, item := range catalog {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return document.Set, out, nil
}

func catalogText(s string, max int) bool {
	if s == "" || len(s) > max || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func catalogPath(s string) bool {
	return len(s) <= 512 && deploymentPath(s)
}

func (c Connection) AgentTool(ctx context.Context, name, id string) (any, error) {
	if c.Issue != "" || c.Catalog.Version == "" {
		return nil, fmt.Errorf("DevKit is unavailable")
	}
	if name == AgentInventory {
		if id != "" {
			return nil, fmt.Errorf("inventory takes no component")
		}
		return c.Catalog, nil
	}
	for _, component := range c.Catalog.Components {
		if component.ID != id {
			continue
		}
		switch name {
		case AgentComponent:
			return struct {
				Revision  string          `json:"revision"`
				Component SharedComponent `json:"component"`
			}{c.Catalog.Revision, component}, nil
		case AgentVerify:
			if component.State != "declared_present_unverified" {
				return nil, fmt.Errorf("component must be active")
			}
			m, err := Verify(ctx, c.Root, id, component.Version)
			if err != nil {
				return nil, err
			}
			return struct {
				Revision string `json:"revision"`
				ID       string `json:"id"`
				Version  string `json:"version"`
				Files    int    `json:"files_verified"`
				SHA256   string `json:"file_list_sha256"`
			}{c.Catalog.Revision, id, m.Version, m.Files, m.SHA256}, nil
		}
	}
	return nil, fmt.Errorf("unknown DevKit component or tool")
}
