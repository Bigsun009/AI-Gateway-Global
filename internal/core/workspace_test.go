package core

import (
	"aigateway/internal/config"
	"aigateway/internal/workspace"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceAdmission(t *testing.T) {
	base := t.TempDir()
	app := filepath.Join(base, "app")
	state := filepath.Join(app, "gateway-state")
	if e := os.MkdirAll(state, 0700); e != nil {
		t.Fatal(e)
	}
	w, e := workspace.Open(state, app)
	if e != nil {
		t.Fatal(e)
	}
	c := NewPersistent(config.Runtime{}, &memoryStore{}, true)
	c.AttachWorkspace(w, nil)
	cmd := workspace.Command{Op: workspace.CreateProject, Name: "project", Path: filepath.Join(base, "project")}
	if _, e = c.Projects(cmd); !errors.Is(e, ErrUncertain) {
		t.Fatal(e)
	}
	if e = c.Recover(); e != nil {
		t.Fatal(e)
	}
	finish, e := c.admit(false, true)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = c.Projects(cmd); !errors.Is(e, ErrBusy) {
		t.Fatal(e)
	}
	if _, e = c.Projects(workspace.Command{Op: workspace.CatalogView}); e != nil {
		t.Fatal(e)
	}
	finish("")
	if _, e = c.Projects(cmd); e != nil {
		t.Fatal(e)
	}
	if c.projectEditing {
		t.Fatal("maintenance slot leaked")
	}
}

func TestManagedRootOwnerMutationRevokesGrant(t *testing.T) {
	c, id, project := grantFixture(t)
	root := filepath.Join(filepath.Dir(project), "Managed")
	if e := os.Mkdir(root, 0700); e != nil {
		t.Fatal(e)
	}
	_, token, e := c.IssueWorkspaceGrant(true)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = c.Projects(workspace.Command{Op: workspace.SetManagedRoot, Path: root}); e != nil {
		t.Fatal(e)
	}
	if c.AuthorizeWorkspace(token) {
		t.Fatal("old grant survived root change")
	}
	_, token, e = c.IssueWorkspaceGrant(true)
	if e != nil {
		t.Fatal(e)
	}
	finish, e := c.admit(false, true)
	if e != nil {
		t.Fatal(e)
	}
	defer finish("")
	if _, e = c.Projects(workspace.Command{Op: workspace.ClearManagedRoot}); !errors.Is(e, ErrBusy) {
		t.Fatal(e)
	}
	if _, e = c.Projects(workspace.Command{Op: workspace.ImportAttachment, ID: id, Path: filepath.Join(project, "input", "данные.txt")}); !errors.Is(e, ErrBusy) {
		t.Fatal(e)
	}
	info, e := c.WorkspaceTool(token, "workspace_info", "", "")
	if e != nil || info.(workspace.StorageInfo).Root != root {
		t.Fatal(info, e)
	}
}
