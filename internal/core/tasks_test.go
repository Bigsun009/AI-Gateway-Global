package core

import (
	"aigateway/internal/config"
	"errors"
	"testing"
	"time"
)

func TestTaskSlotsNoAuthorityAndBounded(t *testing.T) {
	c := New(config.Runtime{})
	deadline := time.Now().Add(time.Minute)
	agent, done, e := c.admitTask(false, true, deadline)
	if e != nil {
		t.Fatal(e)
	}
	callback, finish, e := c.admitTask(true, false, deadline)
	if e != nil || callback == agent {
		t.Fatal(e)
	}
	s := c.TaskSnapshot()
	if len(s.Active) != 2 || s.Active[1].Binding != "standalone_or_legacy_callback_unverified" {
		t.Fatal(s)
	}
	c.markDispatch(callback)
	if c.TaskSnapshot().Active[1].Phase != "dispatching" {
		t.Fatal("phase")
	}
	finish("")
	done("")
	for i := 0; i < 20; i++ {
		_, f, e := c.admitTask(false, false, deadline)
		if e != nil {
			t.Fatal(e)
		}
		f("")
	}
	s = c.TaskSnapshot()
	if len(s.Active) != 0 || len(s.Recent) != 2 {
		t.Fatal(s)
	}
	*s.Recent[0].FinishedAt = time.Time{}
	if c.TaskSnapshot().Recent[0].FinishedAt.IsZero() {
		t.Fatal("mutable snapshot")
	}
}
func TestTaskCompletionOnceAndFailure(t *testing.T) {
	store := &memoryStore{}
	c := NewPersistent(config.Runtime{}, store, false)
	_, done, e := c.admitTask(false, false, time.Time{})
	if e != nil {
		t.Fatal(e)
	}
	done("")
	id, next, e := c.admitTask(false, false, time.Time{})
	if e != nil {
		t.Fatal(e)
	}
	done("late duplicate")
	if s := c.TaskSnapshot(); len(s.Active) != 1 || s.Active[0].ID != id || c.Status().Uncertain {
		t.Fatal(s)
	}
	store.fail = true
	next("")
	if s := c.TaskSnapshot(); len(s.Active) != 0 || s.Recent[0].Phase != "uncertain" || !c.Status().StorageFault {
		t.Fatal(s)
	}
	if _, _, e = c.admitTask(false, false, time.Time{}); !errors.Is(e, ErrUncertain) {
		t.Fatal(e)
	}
}
