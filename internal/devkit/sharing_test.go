package devkit

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestConnectCatalogueAndVerify(t *testing.T) {
	base := t.TempDir()
	gateway := filepath.Join(base, "Gateway")
	container := filepath.Join(base, "Unpacked release")
	root := filepath.Join(container, "DevKit")
	if err := os.Mkdir(gateway, 0700); err != nil {
		t.Fatal(err)
	}
	fixture(t, root, "1.0")
	if err := Activate(t.Context(), root, "go", "1.0"); err != nil {
		t.Fatal(err)
	}
	index := []byte(`{"schema_version":1,"version":"0.6.0","set":"P03","path_base":"devkit_root","platform":{"os":"windows","architecture":"x86_64"},"components":[
		{"id":"go","name":"Go SDK","purpose":"Build Go applications","version":"1.0","state":"declared_active","path":"components/go/1.0"},
		{"id":"removed","name":"Removed","purpose":"Old SDK","version":"1.0","state":"declared_active","path":"components/removed/1.0"}
	]}`)
	catalog := filepath.Join(root, "DevKit.catalog.json")
	if err := os.WriteFile(catalog, index, 0600); err != nil {
		t.Fatal(err)
	}
	c, err := connectAt(t.Context(), gateway, container)
	if err != nil || c.Root != root || c.Catalog.Index != "indexed" || c.Catalog.Active != 1 || len(c.Catalog.Components) != 1 {
		t.Fatalf("connect: %+v, %v", c, err)
	}
	item := c.Catalog.Components[0]
	if item.Name != "Go SDK" || item.Entry != "components/go/1.0/go/bin/go.exe" || !slices.Contains(c.AgentTools(), AgentVerify) {
		t.Fatal(item)
	}
	if _, err = c.AgentTool(t.Context(), AgentVerify, "go"); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, filepath.FromSlash(item.Entry)), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = c.AgentTool(t.Context(), AgentVerify, "go"); err == nil {
		t.Fatal("changed component passed")
	}
	if _, err = connectAt(t.Context(), gateway, filepath.Join(base, "Missing")); err == nil {
		t.Fatal("invalid folder connected")
	}
	if saved, err := resolveLocation(gateway); err != nil || saved != root {
		t.Fatalf("failed selection replaced working path: %q, %v", saved, err)
	}
	if err = os.WriteFile(catalog, []byte(`{"schema_version":2}`), 0600); err != nil {
		t.Fatal(err)
	}
	fallback := inspectRoot(t.Context(), root)
	if fallback.Catalog.Index != "invalid" || fallback.Catalog.Active != 1 || fallback.Catalog.Revision == c.Catalog.Revision {
		t.Fatalf("invalid optional index hid active SDK or kept stale revision: %+v", fallback)
	}
	if err = os.Remove(catalog); err != nil {
		t.Fatal(err)
	}
	if legacy := inspectRoot(t.Context(), root); legacy.Catalog.Index != "legacy" || legacy.Catalog.Active != 1 {
		t.Fatalf("legacy kit unavailable: %+v", legacy)
	}
}
