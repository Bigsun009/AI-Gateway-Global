package service

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/workspace"
	"os"
	"path/filepath"
	"testing"
)

func TestOfflineWorkspaceSharesOwnership(t *testing.T) {
	base := t.TempDir()
	app := filepath.Join(base, "app")
	if e := os.Mkdir(app, 0700); e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(app, "gateway.cfg")
	cmd := workspace.Command{Op: workspace.CreateProject, Name: "project", Path: filepath.Join(base, "project")}
	r, e := OfflineProjects(p, cmd)
	if e != nil || len(r.Catalog.Projects) != 1 {
		t.Fatal(e)
	}
	store, dirty, e := checkpoint.Open(filepath.Join(app, "gateway-state"))
	if e != nil || !dirty {
		t.Fatal("offline edit cleared checkpoint", e)
	}
	defer store.Close()
	if _, e = OfflineProjects(p, workspace.Command{Op: workspace.CatalogView}); e == nil {
		t.Fatal("second owner admitted")
	}
}
