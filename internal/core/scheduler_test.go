package core

import (
	"aigateway/internal/config"
	"context"
	"errors"
	"testing"
	"time"
)

type scheduleResult struct {
	id     string
	finish func(string) error
	err    error
}

func awaitHead(t *testing.T, c *Core) {
	t.Helper()
	end := time.Now().Add(2 * time.Second)
	for !c.ResourceSnapshot().Queue.AdmissionAttempt {
		if time.Now().After(end) {
			t.Fatal("no queue head")
		}
		time.Sleep(time.Millisecond)
	}
}
func TestScheduledAdmissionAfterReleaseOrQuarantine(t *testing.T) {
	for _, reason := range []string{"", "ambiguous"} {
		t.Run(reason, func(t *testing.T) {
			c := New(config.Runtime{})
			id, done, e := c.admitTask(false, false, time.Time{})
			if e != nil {
				t.Fatal(e)
			}
			if !c.markDispatch(id) {
				t.Fatal("dispatch")
			}
			defer done("")
			ctx, cancel := context.WithTimeout(WithQueuedAdmission(context.Background()), 3*time.Second)
			defer cancel()
			out := make(chan scheduleResult, 1)
			go func() {
				id, f, e := c.admitScheduled(ctx, false, false, time.Time{}, taskProof{})
				out <- scheduleResult{id, f, e}
			}()
			awaitHead(t, c)
			if s := c.ResourceSnapshot(); len(s.Leases) != 1 || s.Leases[0].TaskID != id {
				t.Fatal(s)
			}
			if _, _, e := c.admitScheduled(context.Background(), false, false, time.Time{}, taskProof{}); !errors.Is(e, ErrBusy) {
				t.Fatal(e)
			}
			done(reason)
			select {
			case r := <-out:
				if reason != "" {
					if !errors.Is(r.err, ErrUncertain) {
						t.Fatal(r.err)
					}
					return
				}
				if r.err != nil || r.id == id {
					t.Fatal(r.err)
				}
				if e := r.finish(""); e != nil {
					t.Fatal(e)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if len(c.ResourceSnapshot().Leases) != 0 {
				t.Fatal("leaked lease")
			}
		})
	}
}
func TestQueueDoesNotBlockCallbackAndCancellation(t *testing.T) {
	c := New(config.Runtime{})
	_, done, e := c.admitTask(false, true, time.Time{})
	if e != nil {
		t.Fatal(e)
	}
	defer done("")
	ctx, cancel := context.WithCancel(WithQueuedAdmission(context.Background()))
	defer cancel()
	out := make(chan error, 1)
	go func() {
		_, f, e := c.admitScheduled(ctx, false, false, time.Time{}, taskProof{})
		if e == nil {
			f("")
		}
		out <- e
	}()
	awaitHead(t, c)
	_, child, e := c.admitScheduled(context.Background(), true, false, time.Time{}, taskProof{})
	if e != nil {
		t.Fatal(e)
	}
	defer child("")
	cancel()
	select {
	case e := <-out:
		if !errors.Is(e, ErrQueueWait) {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("cancel stuck")
	}
	if s := c.ResourceSnapshot(); len(s.Leases) != 2 || s.Queue.AdmissionAttempt {
		t.Fatal(s)
	}
}
func TestQueueCancelledDuringDurableAdmission(t *testing.T) {
	s := &blockedCheckpoint{make(chan bool, 1), make(chan struct{}, 2)}
	c := NewPersistent(config.Runtime{}, s, false)
	defer close(s.resume)
	ctx, cancel := context.WithCancel(WithQueuedAdmission(context.Background()))
	defer cancel()
	out := make(chan error, 1)
	go func() {
		_, f, e := c.admitScheduled(ctx, false, false, time.Time{}, taskProof{})
		if e == nil {
			f("")
		}
		out <- e
	}()
	select {
	case dirty := <-s.entered:
		if !dirty {
			t.Fatal("not dirty")
		}
	case <-time.After(time.Second):
		t.Fatal("no admission")
	}
	cancel()
	s.resume <- struct{}{}
	select {
	case dirty := <-s.entered:
		if dirty {
			t.Fatal("not clean")
		}
	case <-time.After(time.Second):
		t.Fatal("no settlement")
	}
	s.resume <- struct{}{}
	select {
	case e := <-out:
		if !errors.Is(e, ErrQueueWait) {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("cancel stuck")
	}
	if s := c.ResourceSnapshot(); len(s.Leases) != 0 || s.RecoveryRequired || s.Queue.AdmissionAttempt {
		t.Fatal(s)
	}
}
