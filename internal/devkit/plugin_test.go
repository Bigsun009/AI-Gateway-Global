package devkit

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCanonicalPluginDiscovery(t *testing.T) {
	p := t.TempDir()
	if _, e := resolveLocation(filepath.Join(p, "Gateway")); e == nil {
		t.Fatal("absent plugin accepted")
	}
	root := filepath.Join(p, "DevKit")
	if e := os.Mkdir(root, 0700); e != nil {
		t.Fatal(e)
	}
	manifest := filepath.Join(root, "DevKit.json")
	if e := os.WriteFile(manifest, []byte(`{"schema":1,"plugin_id":"ai-devkit","devkit_version":"0.5.3","platform":"windows-amd64","packages":[]}`), 0600); e != nil {
		t.Fatal(e)
	}
	if r, e := resolveLocation(filepath.Join(p, "Gateway")); e != nil || r != root {
		t.Fatal(r, e)
	}
	if e := os.WriteFile(manifest, []byte(`{"schema":99}`), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := resolveLocation(filepath.Join(p, "Gateway")); e == nil {
		t.Fatal("invalid manifest accepted")
	}
	if e := os.Remove(manifest); e != nil {
		t.Fatal(e)
	}
	if e := os.Mkdir(filepath.Join(p, "AI DevKit"), 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := resolveLocation(filepath.Join(p, "Gateway")); e == nil {
		t.Fatal("ambiguous plugin accepted")
	}
}

func TestConfiguredLocation(t *testing.T) {
	parent := t.TempDir()
	gateway := filepath.Join(parent, "AI Gateway")
	preferred := filepath.Join(parent, "DevKit")
	external := filepath.Join(t.TempDir(), "Инструменты разработки")
	makeKit := func(root string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(root, "SDK"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	makeKit(filepath.Join(gateway, "DevKit"))
	if root, err := resolveLocation(gateway); err == nil || root != preferred {
		t.Fatal("looked inside the program directory", root, err)
	}
	makeKit(preferred)
	if root, err := resolveLocation(gateway); err != nil || root != preferred {
		t.Fatal("parent directory discovery failed", root, err)
	}
	makeKit(external)
	if err := saveLocation(gateway, external); err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(external)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveLocation(gateway, filepath.Join(external, "missing")); err == nil {
		t.Fatal("accepted invalid replacement")
	}
	if root, err := resolveLocation(gateway); err != nil || root != canonical {
		t.Fatal("saved directory not used", root, err)
	}
	if err := os.Rename(external, external+"-offline"); err != nil {
		t.Fatal(err)
	}
	if root, err := resolveLocation(gateway); err == nil || root != canonical {
		t.Fatal("silently switched to another installation", root, err)
	}
}
