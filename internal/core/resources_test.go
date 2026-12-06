package core

import (
	"aigateway/internal/config"
	"aigateway/internal/core/subengine/resource"
	"context"
	"errors"
	"testing"
	"time"
)

func TestResourceAdmissionAndQuarantine(t *testing.T) {
	s := &memoryStore{}
	c := NewPersistent(config.Runtime{}, s, false)
	id, done, e := c.admitTask(false, true, time.Time{})
	if e != nil {
		t.Fatal(e)
	}
	if !c.markDispatch(id) {
		t.Fatal("dispatch")
	}
	child, finish, e := c.admitTask(true, false, time.Time{})
	if e != nil {
		t.Fatal(e)
	}
	if !c.markDispatch(child) {
		t.Fatal("child dispatch")
	}
	snap := c.ResourceSnapshot()
	if len(snap.Leases) != 2 || snap.Dimensions[resource.UI].Reserved != 1 || snap.Dimensions[resource.Model].Reserved != 1 || snap.Dimensions[resource.Agent].Reserved != 1 {
		t.Fatal(snap)
	}
	finish("unknown")
	done("")
	snap = c.ResourceSnapshot()
	if !snap.RecoveryRequired || len(snap.Leases) != 1 || snap.Leases[0].Phase != "quarantined" || snap.Leases[0].TaskID != child {
		t.Fatal(snap)
	}
	s.fail = true
	if !errors.Is(c.Recover(), ErrStorage) || len(c.ResourceSnapshot().Leases) != 1 {
		t.Fatal("failed recovery cleared lease")
	}
	s.fail = false
	if e = c.Recover(); e != nil || len(c.ResourceSnapshot().Leases) != 0 {
		t.Fatal(e)
	}
}
func TestResourceCheckpointFailureNoDispatch(t *testing.T) {
	c := NewPersistent(config.Runtime{}, &memoryStore{fail: true}, false)
	if _, e := c.admit(false, false); !errors.Is(e, ErrStorage) {
		t.Fatal(e)
	}
	s := c.ResourceSnapshot()
	if !s.RecoveryRequired || len(s.Leases) != 0 {
		t.Fatal(s)
	}
}
func TestCancelBeforeAttachAndStale(t *testing.T) {
	c := New(config.Runtime{})
	id, done, e := c.admitTask(false, false, time.Time{})
	if e != nil {
		t.Fatal(e)
	}
	if !c.RequestCancel(id) || c.markDispatch(id) {
		t.Fatal("cancelled dispatch")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if c.attachCancel(id, cancel) || ctx.Err() != nil {
		t.Fatal("late registration")
	}
	done("")
	next, finish, e := c.admitTask(false, false, time.Time{})
	if e != nil {
		t.Fatal(e)
	}
	defer finish("")
	if c.RequestCancel(id) || !c.markDispatch(next) {
		t.Fatal("stale cancel")
	}
}
func TestCancelParentRejectsNewLegacyCallback(t *testing.T) {
	c := New(config.Runtime{})
	id, done, e := c.admitTask(false, true, time.Time{})
	if e != nil {
		t.Fatal(e)
	}
	defer done("")
	if !c.markDispatch(id) || !c.RequestCancel(id) {
		t.Fatal("cancel")
	}
	if _, e = c.admit(true, false); !errors.Is(e, ErrBusy) {
		t.Fatal(e)
	}
}

func TestCancelStrictParentDrainsGrantAndChild(t *testing.T) {
	c, _, _ := grantFixture(t)
	_, token, e := c.IssueWorkspaceGrant(false)
	if e != nil {
		t.Fatal(e)
	}
	ticket, e := c.IssueAgentTicket(token)
	if e != nil {
		t.Fatal(e)
	}
	parent, done, e := c.admitBoundTask(false, true, time.Time{}, taskProof{start: ticket.StartToken})
	if e != nil {
		t.Fatal(e)
	}
	defer done("")
	parentCtx, parentCancel := context.WithCancel(context.Background())
	defer parentCancel()
	if !c.attachCancel(parent, parentCancel) || !c.markDispatch(parent) {
		t.Fatal("parent dispatch")
	}
	child, finish, e := c.admitBoundTask(true, false, time.Time{}, taskProof{callback: ticket.CallbackToken, seq: 1})
	if e != nil {
		t.Fatal(e)
	}
	defer finish("")
	childCtx, childCancel := context.WithCancel(context.Background())
	defer childCancel()
	if !c.attachCancel(child, childCancel) || !c.markDispatch(child) {
		t.Fatal("child dispatch")
	}
	c.grants.mu.Lock()
	block := &blockingScope{c.grants.current.scope, make(chan struct{}), make(chan struct{}), make(chan struct{})}
	c.grants.current.scope = block
	c.grants.mu.Unlock()
	defer close(block.proceed)
	readDone := make(chan error, 1)
	go func() { _, e := c.WorkspaceTool(token, "read_text", "input/данные.txt", ""); readDone <- e }()
	select {
	case <-block.entered:
	case <-time.After(time.Second):
		t.Fatal("scope not entered")
	}
	requested := make(chan bool, 1)
	go func() { requested <- c.RequestCancel(parent) }()
	select {
	case ok := <-requested:
		if !ok {
			t.Fatal("cancel rejected")
		}
	case <-time.After(time.Second):
		t.Fatal("cancel blocked on I/O")
	}
	if parentCtx.Err() != context.Canceled || childCtx.Err() != context.Canceled || c.AuthorizeWorkspace(token) {
		t.Fatal("cancellation not propagated / grant still live")
	}
	snap := c.ResourceSnapshot()
	if len(snap.Leases) != 2 {
		t.Fatal("premature release", snap)
	}
	select {
	case <-block.closed:
		t.Fatal("scope closed while I/O running")
	default:
	}
	if _, _, e = c.admitBoundTask(true, false, time.Time{}, taskProof{callback: ticket.CallbackToken, seq: 2}); !errors.Is(e, ErrBusy) {
		t.Fatal("new callback", e)
	}
	// The deferred resume happens before deferred task settlement and grant drain.
}
