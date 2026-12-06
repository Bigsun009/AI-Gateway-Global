package core

import (
	"aigateway/internal/config"
	"aigateway/internal/workspace"
	"errors"
	"testing"
	"time"
)

type blockedCheckpoint struct {
	entered chan bool
	resume  chan struct{}
}

func (s *blockedCheckpoint) Save(dirty bool) error { s.entered <- dirty; <-s.resume; return nil }

func TestCheckpointIODoesNotHoldCoreMutex(t *testing.T) {
	c, _, _ := grantFixture(t)
	s := &blockedCheckpoint{make(chan bool, 1), make(chan struct{}, 2)}
	c.checkpoint = s
	type result struct {
		done func(string)
		err  error
	}
	admitted := make(chan result, 1)
	go func() { d, e := c.admit(false, false); admitted <- result{d, e} }()
	t.Cleanup(func() { close(s.resume) })
	select {
	case dirty := <-s.entered:
		if !dirty {
			t.Fatal("not dirty")
		}
	case <-time.After(time.Second):
		t.Fatal("checkpoint did not start")
	}
	checks := make(chan error, 1)
	go func() {
		if r := c.ResourceSnapshot(); len(r.Leases) != 1 || r.Leases[0].Phase != "reserved" || !r.TransitionInProgress {
			checks <- errors.New("resource reservation not visible during checkpoint I/O")
			return
		}
		if c.Status().UIActive || !c.TaskSnapshot().TransitionInProgress {
			checks <- errors.New("reservation not visible / premature admission")
			return
		}
		if _, e := c.admit(true, false); !errors.Is(e, ErrBusy) {
			checks <- errors.New("parallel admission")
			return
		}
		if e := c.Recover(); !errors.Is(e, ErrBusy) {
			checks <- errors.New("parallel recovery")
			return
		}
		if _, _, e := c.IssueWorkspaceGrant(false); !errors.Is(e, ErrBusy) {
			checks <- errors.New("grant during reservation")
			return
		}
		if _, e := c.Projects(workspace.Command{Op: workspace.SelectProject}); !errors.Is(e, ErrBusy) {
			checks <- errors.New("project mutation during reservation")
			return
		}
		checks <- nil
	}()
	select {
	case e := <-checks:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("Core blocked on I/O")
	}
	s.resume <- struct{}{}
	var r result
	select {
	case r = <-admitted:
		if r.err != nil {
			t.Fatal(r.err)
		}
	case <-time.After(time.Second):
		t.Fatal("admission blocked")
	}
	closed := make(chan struct{})
	go func() { r.done(""); close(closed) }()
	select {
	case dirty := <-s.entered:
		if dirty {
			t.Fatal("not clean")
		}
	case <-time.After(time.Second):
		t.Fatal("completion not started")
	}
	probe := make(chan bool, 1)
	go func() { probe <- c.Status().UIActive && c.TaskSnapshot().TransitionInProgress }()
	select {
	case active := <-probe:
		if !active {
			t.Fatal("premature release")
		}
	case <-time.After(time.Second):
		t.Fatal("Core blocked on completion I/O")
	}
	s.resume <- struct{}{}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("completion blocked")
	}
	if c.Status().UIActive || c.TaskSnapshot().TransitionInProgress {
		t.Fatal("slot not released")
	}
}
func TestUnknownStartupStillFailsClosed(t *testing.T) {
	c := NewPersistent(config.Runtime{}, &memoryStore{dirty: true}, true)
	if _, _, e := c.admitTask(false, false, time.Time{}); !errors.Is(e, ErrUncertain) {
		t.Fatal(e)
	}
	if len(c.TaskSnapshot().Active) != 0 || c.TaskSnapshot().Recovery != "global_checkpoint_v1" {
		t.Fatal("false recovery identity")
	}
}
