package core

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/config"
	"aigateway/internal/workspace"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTicketBoundLifecycleDurable(t *testing.T) {
	store, dirty, e := checkpoint.Open(filepath.Join(t.TempDir(), "state"))
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	c := NewPersistent(config.Runtime{}, store, dirty)
	if e = c.Recover(); e != nil {
		t.Fatal(e)
	}
	ticket, e := c.IssueAgentTicket("")
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = c.admitBoundTask(true, false, time.Time{}, taskProof{callback: ticket.CallbackToken, seq: 1}); !errors.Is(e, ErrBinding) {
		t.Fatal(e)
	}
	if _, e = c.admit(false, true); !errors.Is(e, ErrBinding) {
		t.Fatal("legacy stole ticket", e)
	}
	if _, _, e = c.admitBoundTask(false, true, time.Time{}, taskProof{start: strings.Repeat("x", 64)}); !errors.Is(e, ErrBinding) {
		t.Fatal(e)
	}
	parent, done, e := c.admitBoundTask(false, true, time.Now().Add(time.Minute), taskProof{start: ticket.StartToken})
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = c.admitBoundTask(true, false, time.Time{}, taskProof{callback: ticket.CallbackToken, seq: 1}); !errors.Is(e, ErrBinding) {
		t.Fatal("callback before parent dispatch", e)
	}
	if !c.markDispatch(parent) {
		t.Fatal("parent dispatch")
	}
	if _, e = c.admit(true, false); !errors.Is(e, ErrBinding) {
		t.Fatal("legacy bypass", e)
	}
	for _, proof := range []taskProof{{callback: ticket.CallbackToken, seq: 2}, {callback: ticket.StartToken, seq: 1}, {callback: strings.Repeat("a", 64), seq: 1}} {
		if _, _, e = c.admitBoundTask(true, false, time.Time{}, proof); !errors.Is(e, ErrBinding) {
			t.Fatal(e)
		}
	}
	child, finish, e := c.admitBoundTask(true, false, time.Time{}, taskProof{callback: ticket.CallbackToken, seq: 1})
	if e != nil {
		t.Fatal(e)
	}
	if !c.markDispatch(child) {
		t.Fatal("callback dispatch")
	}
	s := c.TaskSnapshot()
	if len(s.Active) != 2 || s.Active[1].ParentTaskID != parent || s.Active[1].SessionID != ticket.SessionID || s.Journal.Records[1].ParentID != parent {
		t.Fatal(s)
	}
	finish("")
	if _, _, e = c.admitBoundTask(true, false, time.Time{}, taskProof{callback: ticket.CallbackToken, seq: 1}); !errors.Is(e, ErrBinding) {
		t.Fatal("replay", e)
	}
	child, finish, e = c.admitBoundTask(true, false, time.Time{}, taskProof{callback: ticket.CallbackToken, seq: 2})
	if e != nil {
		t.Fatal(e)
	}
	done("") // parent ends before child dispatch; child must not start now
	if c.markDispatch(child) {
		t.Fatal("dispatch after parent completion")
	}
	finish("")
	if _, _, e = c.admitBoundTask(false, true, time.Time{}, taskProof{start: ticket.StartToken}); !errors.Is(e, ErrBinding) {
		t.Fatal("replayed start", e)
	}
	if _, _, e = c.admitBoundTask(true, false, time.Time{}, taskProof{callback: ticket.CallbackToken, seq: 3}); !errors.Is(e, ErrBinding) {
		t.Fatal("late callback", e)
	}
	if s = c.TaskSnapshot(); s.Journal.Dirty() || len(s.Journal.Records) != 3 || c.Status().Uncertain {
		t.Fatal(s)
	}
}
func TestTicketGrantProjectAndExpiry(t *testing.T) {
	c, project, _ := grantFixture(t)
	_, token, e := c.IssueWorkspaceGrant(false)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = c.IssueAgentTicket(strings.Repeat("x", 64)); !errors.Is(e, ErrGrant) {
		t.Fatal(e)
	}
	ticket, e := c.IssueAgentTicket(token)
	if e != nil || ticket.ProjectID != project {
		t.Fatal(ticket, e)
	}
	if st, ok := c.WorkspaceGrantStatus(); !ok || st.Binding != "ticket_pending" || st.Active {
		t.Fatal(st)
	}
	if _, e = c.Projects(workspace.Command{Op: workspace.SelectProject, ID: project}); e != nil {
		t.Fatal(e)
	}
	if c.AuthorizeWorkspace(token) {
		t.Fatal("project edit retained grant")
	}
	if _, _, e = c.admitBoundTask(false, true, time.Time{}, taskProof{start: ticket.StartToken}); !errors.Is(e, ErrBinding) {
		t.Fatal("stale project ticket", e)
	}
	_, token, e = c.IssueWorkspaceGrant(false)
	if e != nil {
		t.Fatal(e)
	}
	ticket, e = c.IssueAgentTicket(token)
	if e != nil {
		t.Fatal(e)
	}
	c.RevokeWorkspaceGrant()
	if _, _, e = c.admitBoundTask(false, true, time.Time{}, taskProof{start: ticket.StartToken}); !errors.Is(e, ErrGrant) {
		t.Fatal("revoked grant start", e)
	}
	if c.Status().Uncertain || c.Status().UIActive {
		t.Fatal(c.Status())
	}
	_, token, e = c.IssueWorkspaceGrant(false)
	if e != nil {
		t.Fatal(e)
	}
	ticket, e = c.IssueAgentTicket(token)
	if e != nil {
		t.Fatal(e)
	}
	id, done, e := c.admitBoundTask(false, true, time.Time{}, taskProof{start: ticket.StartToken})
	if e != nil {
		t.Fatal(e)
	}
	defer done("")
	if _, e = c.WorkspaceTool(token, "read_text", "input/данные.txt", ""); !errors.Is(e, ErrGrant) {
		t.Fatal("grant activated before dispatch", e)
	}
	if !c.markDispatch(id) {
		t.Fatal("dispatch failed")
	}
	st, ok := c.WorkspaceGrantStatus()
	if !ok || st.TaskID != id || st.Binding != "ticket_bound_task" || st.Project != project {
		t.Fatal(st)
	}
	if _, e = c.WorkspaceTool(token, "read_text", "input/данные.txt", ""); e != nil {
		t.Fatal(e)
	}
	c.mu.Lock()
	c.binding.expires = time.Now().Add(-time.Second)
	c.mu.Unlock()
	if _, _, e = c.admitBoundTask(true, false, time.Time{}, taskProof{callback: ticket.CallbackToken, seq: 1}); !errors.Is(e, ErrBinding) {
		t.Fatal("expired callback", e)
	}
}

// Block a real pinned scope operation without holding any grant mutex.
type blockingScope struct {
	workspaceScope
	entered chan struct{}
	proceed chan struct{}
	closed  chan struct{}
}

func (s *blockingScope) Read(p string) (string, error) {
	close(s.entered)
	<-s.proceed
	return s.workspaceScope.Read(p)
}
func (s *blockingScope) Close() { s.workspaceScope.Close(); close(s.closed) }
func TestGrantRevocationPublishesBeforeDrain(t *testing.T) {
	c, _, _ := grantFixture(t)
	_, token, e := c.IssueWorkspaceGrant(false)
	if e != nil {
		t.Fatal(e)
	}
	done, e := c.admit(false, true)
	if e != nil {
		t.Fatal(e)
	}
	defer done("")
	c.grants.mu.Lock()
	block := &blockingScope{c.grants.current.scope, make(chan struct{}), make(chan struct{}), make(chan struct{})}
	c.grants.current.scope = block
	c.grants.mu.Unlock()
	result := make(chan error, 1)
	go func() { _, e := c.WorkspaceTool(token, "read_text", "input/данные.txt", ""); result <- e }()
	var release sync.Once
	resume := func() { release.Do(func() { close(block.proceed) }) }
	defer resume()
	select {
	case <-block.entered:
	case <-time.After(time.Second):
		t.Fatal("read not entered")
	}
	if _, e = c.WorkspaceTool(token, "list_files", ".", ""); !errors.Is(e, ErrBusy) {
		t.Fatal("unbounded queue", e)
	}
	revoked := make(chan struct{})
	go func() { c.RevokeWorkspaceGrant(); close(revoked) }()
	deadline := time.Now().Add(time.Second)
	for c.AuthorizeWorkspace(token) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if c.AuthorizeWorkspace(token) {
		t.Fatal("revocation waits on blocked I/O")
	}
	if _, ok := c.WorkspaceGrantStatus(); ok {
		t.Fatal("revoked snapshot still published")
	}
	if _, e = c.WorkspaceTool(token, "read_text", "input/данные.txt", ""); !errors.Is(e, ErrGrant) {
		t.Fatal(e)
	}
	if !c.Status().UIActive {
		t.Fatal("Core inaccessible")
	}
	select {
	case <-revoked:
		t.Fatal("drain did not wait")
	case <-block.closed:
		t.Fatal("scope closed during I/O")
	default:
	}
	resume()
	select {
	case e := <-result:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("read did not finish")
	}
	select {
	case <-revoked:
	case <-time.After(time.Second):
		t.Fatal("drain did not finish")
	}
	select {
	case <-block.closed:
	default:
		t.Fatal("scope not closed")
	}
}

func TestParentCompletionCancelsBoundCallback(t *testing.T) {
	c := New(config.Runtime{})
	ticket, e := c.IssueAgentTicket("")
	if e != nil {
		t.Fatal(e)
	}
	deadline := time.Now().Add(time.Minute)
	parent, done, e := c.admitBoundTask(false, true, deadline, taskProof{start: ticket.StartToken})
	if e != nil {
		t.Fatal(e)
	}
	if !c.markDispatch(parent) {
		t.Fatal("parent dispatch")
	}
	child, finish, e := c.admitBoundTask(true, false, time.Now().Add(time.Hour), taskProof{callback: ticket.CallbackToken, seq: 1})
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel, e := c.callbackContext(context.Background(), child)
	if e != nil {
		t.Fatal(e)
	}
	defer cancel()
	if d, ok := ctx.Deadline(); !ok || !d.Equal(deadline) {
		t.Fatal(d, deadline)
	}
	if !c.markDispatch(child) {
		t.Fatal("child dispatch")
	}
	done("")
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("child not cancelled")
	}
	finish("callback cancelled after dispatch")
	if !c.Status().Uncertain {
		t.Fatal("cancellation mistaken for success")
	}
}
