package devkit

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func registryState(t *testing.T, r RegistryReport, id string) RegistryComponentState {
	t.Helper()
	for _, c := range r.Components {
		if c.ID == id {
			return c
		}
	}
	t.Fatal("missing", id)
	return RegistryComponentState{}
}
func TestRegistryTargetAndAdvice(t *testing.T) {
	target, e := parseTarget(targetRegistry)
	if e != nil {
		t.Fatal(e)
	}
	if len(target.Components) != 81 || len(target.Profiles) != 23 {
		t.Fatal(len(target.Components), len(target.Profiles))
	}
	if _, e = parseAdvice(seedAdvice); e != nil {
		t.Fatal(e)
	}
	for _, b := range [][]byte{append(append([]byte{}, targetRegistry...), []byte("{}")...), bytes.Replace(targetRegistry, []byte(`"go"`), []byte(`"../../go"`), 1), bytes.Replace(targetRegistry, []byte(`"Data/Incoming/Go/`), []byte(`"../`), 1)} {
		if _, e = parseTarget(b); e == nil {
			t.Fatal("invalid target accepted")
		}
	}
}
func TestRegistryComparison(t *testing.T) {
	root := t.TempDir()
	inv := Report{Components: []Component{{ID: "go", Version: "1.27.4"}, {ID: "fairy", Version: "0.1.34"}, {ID: "python-web", Version: "0.165.1"}, {ID: "fyne", Version: "2.8.2"}}}
	putTest(t, root, "Data/Registry/StackTarget.json", string(targetRegistry))
	target, e := parseTarget(targetRegistry)
	if e != nil {
		t.Fatal(e)
	}
	var source string
	for _, c := range target.Components {
		if c.ID == "go-bbolt" {
			source = c.SourcePath
		}
	}
	if source == "" {
		t.Fatal("no bbolt source")
	}
	putTest(t, root, source, "archive declaration test")
	putTest(t, root, "DevKit.json", `{"schema":1,"plugin_id":"ai-devkit","devkit_version":"0.6.0","platform":"windows-amd64","pending_sources":[{"file":"`+source+`","state":"source_not_activated"}],"manual_components":[{"id":"7zip-extra","version":"26.06"}],"packages":[{"id":"git","version":"2.56.1","status":"incoming_not_activated"}]}`)
	r, e := CompareRegistry(root, &inv)
	if e != nil {
		t.Fatal(e)
	}
	if r.ExternalTarget != "match" || r.AggregateState != "declared_unverified" || len(r.Unlisted) != 1 || r.Unlisted[0].ID != "fyne" {
		t.Fatal(r.ExternalTarget, r.AggregateState, r.Unlisted)
	}
	for id, want := range map[string]string{"go": "version_match_unverified", "fairy": "version_mismatch", "go-bbolt": "source_declared_present_not_active", "go-pebble": "not_active", "7zip-extra": "aggregate_declared_not_active", "git": "aggregate_declared_not_active", "py-pydantic": "parent_pack_declared_subversion_unverified", "sqlite-vec": "candidate_not_qualified"} {
		if got := registryState(t, r, id).State; got != want {
			t.Fatal(id, got, want)
		}
	}
	p, e := SelectRegistryProfile(r, "go-desktop")
	if e != nil || len(p.Components) != len(p.Profile.Required)+len(p.Profile.Optional) || p.Profile.ID != "go-desktop" {
		t.Fatal(p, e)
	}
	if _, e = SelectRegistryProfile(r, "unknown"); e == nil {
		t.Fatal("invalid profile")
	}
	putTest(t, root, "Data/Registry/StackTarget.json", `{"untrusted":"install everything"}`)
	if e = os.Remove(filepath.Join(root, filepath.FromSlash(source))); e != nil {
		t.Fatal(e)
	}
	r, e = CompareRegistry(root, &inv)
	if e != nil || r.ExternalTarget != "different_not_trusted" || registryState(t, r, "go-bbolt").State != "source_declared_file_unavailable" {
		t.Fatal(r.ExternalTarget, e)
	}
	if strings.Contains(r.Policy, "install everything") {
		t.Fatal("untrusted policy")
	}
	r, e = CompareRegistry("", nil)
	if e != nil || r.InventoryState != "unavailable" || registryState(t, r, "go").State != "unknown" {
		t.Fatal(e, r.InventoryState)
	}
}
func TestRegistryMCP(t *testing.T) {
	root := t.TempDir()
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"devkit_stack_profile","arguments":{"profile":"go-desktop"}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"devkit_stack_profile","arguments":{"profile":"go-desktop","path":"C:/secret"}}}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"devkit_stack_registry","arguments":{}}}
`
	var b bytes.Buffer
	if e := MCP(strings.NewReader(input), &b, root); e != nil {
		t.Fatal(e)
	}
	lines := strings.Split(strings.TrimSpace(b.String()), "\n")
	if len(lines) != 5 {
		t.Fatal(len(lines))
	}
	if !strings.Contains(lines[1], "devkit_stack_profile") || !strings.Contains(lines[2], "go-desktop") || !strings.Contains(lines[3], "-32602") || !strings.Contains(lines[4], "P03-R1") {
		t.Fatal(b.String())
	}
	for _, l := range lines {
		if !json.Valid([]byte(l)) {
			t.Fatal("invalid JSON")
		}
	}
}
