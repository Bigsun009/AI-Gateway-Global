package devkit

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// The Gateway's approved target is compiled into both executables. A different
// external target is reported, not automatically trusted or imported.
//
//go:embed stack_target.json
var targetRegistry []byte

const targetLimit = 256 << 10

type TargetComponent struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Version    string `json:"version"`
	Kind       string `json:"kind"`
	PackID     string `json:"pack_id,omitempty"`
	SourcePath string `json:"source_path,omitempty"`
}
type TargetProfile struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Condition    string   `json:"condition"`
	Required     []string `json:"required"`
	Optional     []string `json:"optional"`
	Alternatives []string `json:"alternatives"`
	Checks       string   `json:"checks"`
}
type StackTarget struct {
	Schema        int               `json:"schema"`
	Revision      string            `json:"revision"`
	DevKitVersion string            `json:"devkit_version"`
	Platform      string            `json:"platform"`
	Policy        string            `json:"policy"`
	Components    []TargetComponent `json:"components"`
	Profiles      []TargetProfile   `json:"profiles"`
}
type RegistryComponentState struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	TargetVersion string `json:"target_version"`
	ActualVersion string `json:"actual_version,omitempty"`
	State         string `json:"state"`
}
type RegistryReport struct {
	Revision       string                   `json:"revision"`
	TargetSHA256   string                   `json:"target_sha256"`
	ExternalTarget string                   `json:"external_target"`
	InventoryState string                   `json:"inventory_state"`
	AggregateState string                   `json:"aggregate_state"`
	Policy         string                   `json:"policy"`
	Components     []RegistryComponentState `json:"components"`
	Profiles       []TargetProfile          `json:"profiles"`
	Unlisted       []RegistryComponentState `json:"unlisted,omitempty"`
}
type RegistryProfileReport struct {
	Revision       string                   `json:"revision"`
	TargetSHA256   string                   `json:"target_sha256"`
	ExternalTarget string                   `json:"external_target"`
	InventoryState string                   `json:"inventory_state"`
	AggregateState string                   `json:"aggregate_state"`
	Policy         string                   `json:"policy"`
	Profile        TargetProfile            `json:"profile"`
	Components     []RegistryComponentState `json:"components"`
}

func parseTarget(b []byte) (StackTarget, error) {
	var t StackTarget
	if len(b) > targetLimit {
		return t, fmt.Errorf("target too large")
	}
	if e := decodeStrict(b, &t); e != nil {
		return t, e
	}
	if t.Schema != 1 || !valid(t.Revision) || !valid(t.DevKitVersion) || t.Platform != "windows-amd64" || !safeText(t.Policy, 2048) || len(t.Components) == 0 || len(t.Components) > 256 || len(t.Profiles) == 0 || len(t.Profiles) > 64 {
		return t, fmt.Errorf("invalid stack target")
	}
	ids := map[string]bool{}
	ps := map[string]bool{}
	for _, c := range t.Components {
		if !valid(c.ID) || ids[c.ID] || !safeText(c.Name, 256) || !valid(c.Version) {
			return t, fmt.Errorf("invalid target component")
		}
		ids[c.ID] = true
		if c.PackID != "" {
			if _, ok := locations[c.PackID]; !ok {
				return t, fmt.Errorf("unknown pack")
			}
		}
		switch c.Kind {
		case "pack", "bundled":
			if c.PackID == "" || c.SourcePath != "" {
				return t, fmt.Errorf("invalid pack target")
			}
		case "source":
			if !safeRel(c.SourcePath) || !strings.HasPrefix(c.SourcePath, "Data/Incoming/") {
				return t, fmt.Errorf("invalid source target")
			}
		case "manual", "candidate":
			if c.SourcePath != "" || c.PackID != "" {
				return t, fmt.Errorf("invalid manual or candidate target")
			}
		default:
			return t, fmt.Errorf("unknown target kind")
		}
	}
	for _, p := range t.Profiles {
		if !valid(p.ID) || ps[p.ID] || !safeText(p.Title, 256) || !safeText(p.Condition, 1024) || !safeText(p.Checks, 2048) {
			return t, fmt.Errorf("invalid target profile")
		}
		ps[p.ID] = true
		seen := map[string]bool{}
		for _, id := range append(append([]string{}, p.Required...), p.Optional...) {
			if !ids[id] || seen[id] {
				return t, fmt.Errorf("invalid profile component")
			}
			seen[id] = true
		}
	}
	for _, p := range t.Profiles {
		seen := map[string]bool{}
		for _, id := range p.Alternatives {
			if !ps[id] || id == p.ID || seen[id] {
				return t, fmt.Errorf("invalid alternative")
			}
			seen[id] = true
		}
	}
	return t, nil
}

// Read a bounded regular file below the pinned root. Never follow a path
// supplied by the aggregate manifest or a remote client.
func registryRead(root *os.Root, path string, limit int64) ([]byte, error) {
	s, e := root.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !s.Mode().IsRegular() || s.Size() > limit {
		return nil, fmt.Errorf("invalid registry file")
	}
	f, e := root.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	q, e := f.Stat()
	if e != nil || !q.Mode().IsRegular() || !os.SameFile(s, q) {
		return nil, fmt.Errorf("registry file changed")
	}
	b, e := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("registry file too large")
	}
	return b, e
}

// CompareRegistry compares the trusted target with the actual inventory and
// bounded aggregate declarations. No files are changed, no SDK is activated,
// no external recommendation content is promoted to policy.
func CompareRegistry(root string, inv *Report) (RegistryReport, error) {
	t, e := parseTarget(targetRegistry)
	if e != nil {
		return RegistryReport{}, e
	}
	r := RegistryReport{Revision: t.Revision, TargetSHA256: fmt.Sprintf("%x", sha256.Sum256(targetRegistry)), ExternalTarget: "unavailable", InventoryState: "unavailable", AggregateState: "unavailable", Policy: t.Policy, Profiles: t.Profiles, Components: []RegistryComponentState{}}
	actual := map[string]Component{}
	used := map[string]bool{}
	if inv != nil {
		r.InventoryState = "declared_inventory"
		for _, c := range inv.Components {
			actual[c.ID] = c
		}
	}
	declaredSources := map[string]bool{}
	manual := map[string]string{}
	var fs *os.Root
	if root != "" {
		fs, e = os.OpenRoot(root)
		if e == nil {
			defer fs.Close()
			b, err := registryRead(fs, "Data/Registry/StackTarget.json", targetLimit)
			switch {
			case os.IsNotExist(err):
				r.ExternalTarget = "missing"
			case err != nil:
				r.ExternalTarget = "unreadable"
			case bytes.Equal(b, targetRegistry):
				r.ExternalTarget = "match"
			default:
				r.ExternalTarget = "different_not_trusted"
			}
			b, err = registryRead(fs, "DevKit.json", 1<<20)
			if os.IsNotExist(err) {
				r.AggregateState = "missing"
			} else if err != nil {
				r.AggregateState = "unreadable"
			} else {
				var m struct {
					Schema   int    `json:"schema"`
					PluginID string `json:"plugin_id"`
					Version  string `json:"devkit_version"`
					Platform string `json:"platform"`
					Sources  []struct {
						File  string `json:"file"`
						State string `json:"state"`
					} `json:"pending_sources"`
					Manual []struct {
						ID      string `json:"id"`
						Version string `json:"version"`
					} `json:"manual_components"`
					Packages []struct {
						ID      string `json:"id"`
						Version string `json:"version"`
						Status  string `json:"status"`
					} `json:"packages"`
				}
				if json.Unmarshal(b, &m) != nil || m.Schema != 1 || m.PluginID != "ai-devkit" || m.Version != t.DevKitVersion || m.Platform != t.Platform || len(m.Sources) > 4096 || len(m.Manual) > 256 || len(m.Packages) > 256 {
					r.AggregateState = "invalid_or_incompatible"
				} else {
					r.AggregateState = "declared_unverified"
					for _, s := range m.Sources {
						if s.State == "source_not_activated" && safeRel(s.File) {
							declaredSources[s.File] = true
						}
					}
					for _, s := range m.Manual {
						if valid(s.ID) && valid(s.Version) {
							manual[s.ID] = s.Version
						}
					}
					for _, s := range m.Packages {
						if s.Status == "incoming_not_activated" && valid(s.ID) && valid(s.Version) {
							manual[s.ID] = s.Version
						}
					}
				}
			}
		}
	}
	for _, c := range t.Components {
		s := RegistryComponentState{ID: c.ID, Name: c.Name, TargetVersion: c.Version, State: "unknown"}
		a, ok := actual[c.PackID]
		if c.PackID != "" {
			used[c.PackID] = true
		}
		switch {
		case c.Kind == "candidate":
			s.State = "candidate_not_qualified"
		case c.Kind == "bundled":
			if ok {
				s.State = "parent_pack_declared_subversion_unverified"
			} else if inv != nil {
				s.State = "parent_pack_not_active"
			}
		case ok:
			s.ActualVersion = a.Version
			if strings.TrimPrefix(a.Version, "v") == strings.TrimPrefix(c.Version, "v") {
				s.State = "version_match_unverified"
			} else {
				s.State = "version_mismatch"
			}
		case c.Kind == "source" && fs != nil && declaredSources[c.SourcePath]:
			st, err := fs.Lstat(c.SourcePath)
			if err == nil && st.Mode().IsRegular() {
				s.State = "source_declared_present_not_active"
			} else {
				s.State = "source_declared_file_unavailable"
			}
		case c.Kind == "manual" || c.Kind == "pack":
			if v, ok := manual[c.ID]; ok {
				s.ActualVersion = v
				if v == c.Version {
					s.State = "aggregate_declared_not_active"
				} else {
					s.State = "aggregate_version_mismatch"
				}
			} else if inv != nil {
				s.State = "not_active"
			}
		case inv != nil:
			s.State = "not_active"
		}
		r.Components = append(r.Components, s)
	}
	if inv != nil {
		for _, c := range inv.Components {
			if !used[c.ID] {
				r.Unlisted = append(r.Unlisted, RegistryComponentState{ID: c.ID, Name: c.ID, ActualVersion: c.Version, State: "unlisted_not_recommended_automatically"})
			}
		}
	}
	return r, nil
}

func RegistryProfileIDs() []string {
	t, e := parseTarget(targetRegistry)
	if e != nil {
		return nil
	}
	out := make([]string, 0, len(t.Profiles))
	for _, p := range t.Profiles {
		out = append(out, p.ID)
	}
	return out
}
func SelectRegistryProfile(r RegistryReport, id string) (RegistryProfileReport, error) {
	for _, p := range r.Profiles {
		if p.ID == id {
			out := RegistryProfileReport{Revision: r.Revision, TargetSHA256: r.TargetSHA256, ExternalTarget: r.ExternalTarget, InventoryState: r.InventoryState, AggregateState: r.AggregateState, Policy: r.Policy, Profile: p, Components: []RegistryComponentState{}}
			m := map[string]RegistryComponentState{}
			for _, c := range r.Components {
				m[c.ID] = c
			}
			for _, k := range append(append([]string{}, p.Required...), p.Optional...) {
				out.Components = append(out.Components, m[k])
			}
			return out, nil
		}
	}
	return RegistryProfileReport{}, fmt.Errorf("unknown registry profile")
}

// QueryRegistry uses the existing sidecar handshake and lock. If no plugin is
// attached, return the approved target with unknown availability, not fake facts.
func QueryRegistry(ctx context.Context, id string) (RegistryProfileReport, error) {
	validID := false
	for _, p := range RegistryProfileIDs() {
		if p == id {
			validID = true
			break
		}
	}
	if !validID {
		return RegistryProfileReport{}, fmt.Errorf("unknown registry profile")
	}
	r, e := QueryRegistryReport(ctx)
	if e != nil {
		return RegistryProfileReport{}, e
	}
	return SelectRegistryProfile(r, id)
}

// QueryRegistryReport shares the existing bounded sidecar query. Missing or
// unavailable inventory is explicitly distinguished from the trusted target.
func QueryRegistryReport(ctx context.Context) (RegistryReport, error) {
	inv, e := Query(ctx)
	if e == nil && inv.Registry != nil {
		return *inv.Registry, nil
	}
	if ctx.Err() != nil {
		return RegistryReport{}, ctx.Err()
	}
	return CompareRegistry("", nil)
}
