package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestModelDirectoryPersistAndFailure(t *testing.T) {
	cfg, state, p := registryFixture(t)
	ctx := context.Background()
	root := filepath.Dir(p)
	r, e := ModelDirectory(ctx, cfg, root)
	if e != nil || r.Root != root || len(r.Candidates) != 1 {
		t.Fatal(r, e)
	}
	before, e := os.ReadFile(filepath.Join(state, modelDirectoryFile))
	if e != nil {
		t.Fatal(e)
	}
	r, e = ModelDirectory(ctx, cfg, "")
	if e != nil || r.Root != root {
		t.Fatal(r, e)
	}
	if _, e = ModelDirectory(ctx, cfg, filepath.Join(root, "missing")); e == nil {
		t.Fatal("missing accepted")
	}
	after, e := os.ReadFile(filepath.Join(state, modelDirectoryFile))
	if e != nil || string(before) != string(after) {
		t.Fatal(e)
	}
	if _, e = RegisterModel(ctx, cfg, p, "", nil); e != nil {
		t.Fatal(e)
	}
	l, e := ListModels(cfg)
	if e != nil || len(l.Catalog.Models) != 1 || l.Catalog.Models[0].Summary.Composition.Components != 1 {
		t.Fatal(l, e)
	}
}

func TestFirstRunOfflineCatalogNoConfig(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, "gateway.cfg")
	ctx := context.Background()
	if _, e := ModelDirectory(ctx, cfg, root); e == nil {
		t.Fatal("first run recovery bypass")
	}
	if e := ConfirmOfflineModelIdle(cfg); e != nil {
		t.Fatal(e)
	}
	r, e := ModelDirectory(ctx, cfg, root)
	if e != nil || r.Root != root {
		t.Fatal(r, e)
	}
	if _, e = os.Stat(cfg); !os.IsNotExist(e) {
		t.Fatal("configuration unexpectedly created", e)
	}
}
