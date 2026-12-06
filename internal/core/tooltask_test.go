package core

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/config"
	"aigateway/internal/core/subengine/resource"
	"context"
	"errors"
	"testing"
	"time"
)

func offlineFixture(t *testing.T) (*Core, *checkpoint.Store) {
	t.Helper()
	s, _, err := checkpoint.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.Save(false); err != nil {
		t.Fatal(err)
	}
	return NewOfflineToolCore(s, false), s
}
func TestOfflineToolTaskLifecycle(t *testing.T) {
	c, s := offlineFixture(t)
	if len(c.Models(false)) != 0 {
		t.Fatal("unexpected backend")
	}
	err := c.RunToolTask(context.Background(), func(ctx context.Context) bool {
		v := c.TaskSnapshot()
		if len(v.Active) != 1 || v.Active[0].Route != "toolchain_smoke" || v.Active[0].Phase != "dispatching" {
			t.Fatal(v)
		}
		j := s.Snapshot()
		if !j.Dirty() || j.Records[len(j.Records)-1].ID != v.Active[0].ID {
			t.Fatal(j)
		}
		r := c.ResourceSnapshot()
		if r.Dimensions[resource.Build].Reserved != 1 || len(r.Leases) != 1 {
			t.Fatal(r)
		}
		if e := c.RunToolTask(ctx, func(context.Context) bool { t.Fatal("concurrent dispatch"); return true }); !errors.Is(e, ErrBusy) {
			t.Fatal(e)
		}
		if _, e := c.admit(true, false); !errors.Is(e, ErrModel) {
			t.Fatal(e)
		}
		if !errors.Is(c.Recover(), ErrBusy) {
			t.Fatal("active recovery")
		}
		return true
	})
	if err != nil || s.Snapshot().Dirty() || len(c.ResourceSnapshot().Leases) != 0 {
		t.Fatal(err, s.Snapshot(), c.ResourceSnapshot())
	}
	if e := New(config.Runtime{}).RunToolTask(context.Background(), func(context.Context) bool { return true }); !errors.Is(e, ErrModel) {
		t.Fatal(e)
	}
}
func TestOfflineToolCancellationAndRecovery(t *testing.T) {
	c, s := offlineFixture(t)
	done := make(chan error, 1)
	started := make(chan struct{})
	go func() {
		done <- c.RunToolTask(context.Background(), func(ctx context.Context) bool { close(started); <-ctx.Done(); return false })
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("dispatch timeout")
	}
	id := c.TaskSnapshot().Active[0].ID
	if !c.RequestCancel(id) {
		t.Fatal("cancel")
	}
	select {
	case e := <-done:
		if !errors.Is(e, ErrUncertain) {
			t.Fatal(e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel timeout")
	}
	if !s.Snapshot().Dirty() || c.ResourceSnapshot().Leases[0].Phase != "quarantined" {
		t.Fatal("lost uncertain reservation")
	}
	if e := c.RunToolTask(context.Background(), func(context.Context) bool { t.Fatal("quarantine bypass"); return true }); !errors.Is(e, ErrUncertain) {
		t.Fatal(e)
	}
	if e := c.Recover(); e != nil || s.Snapshot().Dirty() || len(c.ResourceSnapshot().Leases) != 0 {
		t.Fatal(e)
	}
}
func TestOfflineToolStorageFailure(t *testing.T) {
	c, _ := offlineFixture(t)
	store := &memoryStore{fail: true}
	c.checkpoint = store
	if e := c.RunToolTask(context.Background(), func(context.Context) bool { t.Fatal("dispatch without durable intent"); return true }); !errors.Is(e, ErrStorage) {
		t.Fatal(e)
	}
	c, _ = offlineFixture(t)
	store = &memoryStore{}
	c.checkpoint = store
	if e := c.RunToolTask(context.Background(), func(context.Context) bool { store.fail = true; return true }); !errors.Is(e, ErrStorage) {
		t.Fatal(e)
	}
	if !c.Status().StorageFault || len(c.ResourceSnapshot().Leases) != 1 {
		t.Fatal(c.ResourceSnapshot())
	}
}
func TestOfflineToolCancelledBeforeAdmission(t *testing.T) {
	c, s := offlineFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	seq := s.Snapshot().Sequence
	if e := c.RunToolTask(ctx, func(context.Context) bool { t.Fatal("cancel bypass"); return true }); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if s.Snapshot().Sequence != seq {
		t.Fatal("unexpected journal change")
	}
}

func TestToolUncertaintySurvivesReopen(t *testing.T) {
	dir := t.TempDir()
	s, _, err := checkpoint.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Save(false); err != nil {
		_ = s.Close()
		t.Fatal(err)
	}
	c := NewOfflineToolCore(s, false)
	if err = c.RunToolTask(context.Background(), func(context.Context) bool { return false }); !errors.Is(err, ErrUncertain) {
		_ = s.Close()
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, dirty, err := checkpoint.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !dirty || s.Snapshot().Records[0].Route != "toolchain_smoke" || s.Snapshot().Records[0].Phase != "uncertain" {
		t.Fatal(s.Snapshot())
	}
	c = NewOfflineToolCore(s, dirty)
	if err = c.RunToolTask(context.Background(), func(context.Context) bool { t.Fatal("dispatch after restart"); return true }); !errors.Is(err, ErrUncertain) {
		t.Fatal(err)
	}
}

func TestOfflineModelLeaseAndCancellation(t *testing.T) {
	_, s := offlineFixture(t)
	c := NewOfflineModelCore(s, false, 0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := c.RunModelInspection(ctx, func(taskCtx context.Context) bool {
		v := c.TaskSnapshot()
		if len(v.Active) != 1 || v.Active[0].Route != "model_inspect" || v.Active[0].Phase != "dispatching" {
			t.Fatal(v)
		}
		r := c.ResourceSnapshot()
		if r.Dimensions[resource.Model].Reserved != 1 || r.Dimensions[resource.Build].Reserved != 0 || !s.Snapshot().Dirty() {
			t.Fatal(r)
		}
		if !c.RequestCancel(v.Active[0].ID) {
			t.Fatal("cancel")
		}
		<-taskCtx.Done()
		return true // read-only parser returned, no external process remains
	})
	if err != nil || s.Snapshot().Dirty() || len(c.ResourceSnapshot().Leases) != 0 {
		t.Fatal(err, s.Snapshot())
	}
}
