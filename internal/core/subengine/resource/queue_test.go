package resource

import (
	"context"
	"errors"
	"testing"
	"time"
)

func waitQueue(t *testing.T, q *Queue, n int) {
	t.Helper()
	end := time.Now().Add(2 * time.Second)
	for q.Snapshot().Waiting != n {
		if time.Now().After(end) {
			t.Fatalf("queue: %+v", q.Snapshot())
		}
		time.Sleep(time.Millisecond)
	}
}
func TestQueueFIFOAndBound(t *testing.T) {
	q := NewQueue()
	head, e := q.Enter(context.Background(), false)
	if e != nil {
		t.Fatal(e)
	}
	defer head()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	type turn struct {
		i     int
		leave func()
		err   error
	}
	out := make(chan turn, MaxWaiters)
	for i := 0; i < MaxWaiters; i++ {
		go func(i int) { l, e := q.Enter(ctx, true); out <- turn{i, l, e} }(i)
		waitQueue(t, q, i+1)
	}
	if _, e = q.Enter(ctx, true); !errors.Is(e, ErrCapacity) {
		t.Fatal(e)
	}
	if _, e = q.Enter(ctx, false); !errors.Is(e, ErrCapacity) {
		t.Fatal(e)
	}
	head()
	head()
	for i := 0; i < MaxWaiters; i++ {
		select {
		case v := <-out:
			if v.err != nil || v.i != i {
				t.Fatalf("turn: %+v", v)
			}
			v.leave()
			v.leave()
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if s := q.Snapshot(); s.Waiting != 0 || s.AdmissionAttempt {
		t.Fatal(s)
	}
}
func TestQueueCancellationAndHandoff(t *testing.T) {
	for i := 0; i < 100; i++ {
		q := NewQueue()
		head, _ := q.Enter(context.Background(), false)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			if leave, e := q.Enter(ctx, true); e == nil {
				leave()
			}
		}()
		waitQueue(t, q, 1)
		go cancel()
		head()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("handoff stuck")
		}
		if s := q.Snapshot(); s.Waiting != 0 || s.AdmissionAttempt {
			t.Fatal(s)
		}
	}
}
func TestQueueNotification(t *testing.T) {
	q := NewQueue()
	old := q.Changed()
	q.Notify()
	select {
	case <-old:
	default:
		t.Fatal("lost signal")
	}
	select {
	case <-q.Changed():
		t.Fatal("new signal already closed")
	default:
	}
}
