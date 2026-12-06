package core

import (
	"aigateway/internal/agp"
	"aigateway/internal/config"
	"aigateway/internal/workspace"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func grantFixture(t *testing.T) (*Core, string, string) {
	t.Helper()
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
	project := filepath.Join(base, "Проект")
	p, e := w.Create("Проект", project)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(project, "input", "данные.txt"), []byte("данные"), 0600); e != nil {
		t.Fatal(e)
	}
	c := NewPersistent(config.Runtime{}, &memoryStore{}, false)
	c.AttachWorkspace(w, nil)
	t.Cleanup(c.CloseWorkspaceGrants)
	return c, p.ID, project
}
func TestGrantOneAgentOnly(t *testing.T) {
	c, id, project := grantFixture(t)
	st, token, e := c.IssueWorkspaceGrant(false)
	if e != nil || st.Project != id || st.Active || len(token) != 64 {
		t.Fatal(st, e)
	}
	if _, _, e = c.IssueWorkspaceGrant(true); e == nil {
		t.Fatal("second grant issued")
	}
	if _, e = c.WorkspaceTool(token, "read_text", "input/данные.txt", ""); !errors.Is(e, ErrGrant) {
		t.Fatal(e)
	}
	direct, e := c.admit(false, false)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = c.WorkspaceTool(token, "read_text", "input/данные.txt", ""); !errors.Is(e, ErrGrant) {
		t.Fatal(e)
	}
	direct("")
	finish, e := c.admit(false, true)
	if e != nil {
		t.Fatal(e)
	}
	if !c.AuthorizeWorkspace(token) || c.AuthorizeWorkspace(strings.Repeat("a", 64)) {
		t.Fatal("auth")
	}
	got, e := c.WorkspaceTool(token, "read_text", "input/данные.txt", "")
	snapshot, ok := got.(agp.TextSnapshot)
	if e != nil || !ok || snapshot.Text != "данные" || !snapshot.Ref.Verify([]byte(snapshot.Text)) {
		t.Fatal(got, e)
	}
	if _, e = c.WorkspaceTool(token, "write_result", "report.txt", "bad"); e == nil {
		t.Fatal("read only write")
	}
	if _, e = c.Projects(workspace.Command{Op: workspace.SelectProject}); !errors.Is(e, ErrBusy) {
		t.Fatal(e)
	}
	finish("")
	if c.AuthorizeWorkspace(token) {
		t.Fatal("grant survived completion")
	}
	if files, e := os.ReadDir(filepath.Join(project, "output")); e != nil || len(files) != 0 {
		t.Fatal(files, e)
	}
}
func TestGrantOutputsAndLimits(t *testing.T) {
	c, _, project := grantFixture(t)
	st, token, e := c.IssueWorkspaceGrant(true)
	if e != nil {
		t.Fatal(e)
	}
	finish, e := c.admit(false, true)
	if e != nil {
		t.Fatal(e)
	}
	defer finish("")
	for _, name := range []string{"../escape", "input/x", ".env", "CON.txt", "x:stream", "x\\y", "trailing.", "/root"} {
		if _, e := c.WorkspaceTool(token, "write_result", name, "bad"); e == nil {
			t.Fatal("accepted", name)
		}
	}
	path, e := c.WorkspaceTool(token, "write_result", "результат.txt", "42")
	want := "output/gateway-" + st.ID + "/результат.txt"
	if e != nil || path != want {
		t.Fatal(path, e)
	}
	if _, e = c.WorkspaceTool(token, "write_result", "результат.txt", "overwrite"); e == nil {
		t.Fatal("overwrote result")
	}
	raw, e := os.ReadFile(filepath.Join(project, filepath.FromSlash(want)))
	if e != nil || string(raw) != "42" {
		t.Fatal(string(raw), e)
	}
	if _, e = c.WorkspaceTool(token, "write_result", "big.txt", strings.Repeat("x", workspace.MaxOutput+1)); e == nil {
		t.Fatal("oversize")
	}
	for i := 0; i < 64; i++ {
		_, _ = c.WorkspaceTool(token, "list_files", ".", "")
	}
	if _, e = c.WorkspaceTool(token, "list_files", ".", ""); e == nil {
		t.Fatal("call limit")
	}
	c.RevokeWorkspaceGrant()
	if c.AuthorizeWorkspace(token) {
		t.Fatal("revocation failed")
	}
}
func TestGrantExpiredRevokedOnFailureAndSelection(t *testing.T) {
	c, id, _ := grantFixture(t)
	_, token, e := c.IssueWorkspaceGrant(false)
	if e != nil {
		t.Fatal(e)
	}
	c.grants.mu.Lock()
	c.grants.current.status.Expires = time.Now().Add(-time.Second)
	c.grants.publish(c.grants.current)
	c.grants.mu.Unlock()
	if c.AuthorizeWorkspace(token) {
		t.Fatal("expired token admitted")
	}
	_, token, e = c.IssueWorkspaceGrant(false)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = c.Projects(workspace.Command{Op: workspace.SelectProject, ID: id}); e != nil {
		t.Fatal(e)
	}
	if c.AuthorizeWorkspace(token) {
		t.Fatal("project edit retained grant")
	}
	_, token, e = c.IssueWorkspaceGrant(false)
	if e != nil {
		t.Fatal(e)
	}
	finish, e := c.admit(false, true)
	if e != nil {
		t.Fatal(e)
	}
	cb, e := c.admit(true, false)
	if e != nil {
		t.Fatal(e)
	}
	cb("callback failed")
	if c.AuthorizeWorkspace(token) {
		t.Fatal("ambiguous failure retained grant")
	}
	finish("")
	if _, _, e = c.IssueWorkspaceGrant(false); !errors.Is(e, ErrUncertain) {
		t.Fatal(e)
	}
	if e = c.Recover(); e != nil {
		t.Fatal(e)
	}
	c.CloseWorkspaceGrants()
	if _, _, e = c.IssueWorkspaceGrant(false); !errors.Is(e, ErrGrant) {
		t.Fatal(e)
	}
}
