package resource

import (
	"context"
	"sync"
)

// Queue coordinates admission attempts only, never provider execution. There
// are no worker goroutines, and queued requests do not hold resource leases.
const MaxWaiters = 4

type waiter struct{ ready chan struct{} }
type Queue struct {
	mu      sync.Mutex
	active  bool
	waiting []*waiter
	changed chan struct{}
}
type QueueSnapshot struct {
	Capacity         int    `json:"capacity"`
	Waiting          int    `json:"waiting"`
	AdmissionAttempt bool   `json:"admission_attempt"`
	Policy           string `json:"policy"`
}

func NewQueue() *Queue { return &Queue{changed: make(chan struct{})} }
func (q *Queue) Snapshot() QueueSnapshot {
	q.mu.Lock()
	defer q.mu.Unlock()
	return QueueSnapshot{MaxWaiters, len(q.waiting), q.active, "fifo_direct_model_admission_opt_in"}
}
func (q *Queue) Changed() <-chan struct{} { q.mu.Lock(); defer q.mu.Unlock(); return q.changed }
func (q *Queue) Notify() {
	q.mu.Lock()
	defer q.mu.Unlock()
	close(q.changed)
	q.changed = make(chan struct{})
}
func (q *Queue) next() {
	if len(q.waiting) == 0 {
		q.active = false
		return
	}
	w := q.waiting[0]
	q.waiting[0] = nil
	q.waiting = q.waiting[1:]
	close(w.ready)
}
func (q *Queue) Enter(ctx context.Context, wait bool) (func(), error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	q.mu.Lock()
	if !q.active {
		q.active = true
		q.mu.Unlock()
		return q.release(), nil
	}
	if !wait || len(q.waiting) >= MaxWaiters {
		q.mu.Unlock()
		return nil, ErrCapacity
	}
	w := &waiter{make(chan struct{})}
	q.waiting = append(q.waiting, w)
	q.mu.Unlock()
	select {
	case <-w.ready:
		if e := ctx.Err(); e != nil {
			q.release()()
			return nil, e
		}
		return q.release(), nil
	case <-ctx.Done():
		q.mu.Lock()
		for i, x := range q.waiting {
			if x == w {
				copy(q.waiting[i:], q.waiting[i+1:])
				q.waiting[len(q.waiting)-1] = nil
				q.waiting = q.waiting[:len(q.waiting)-1]
				q.mu.Unlock()
				return nil, ctx.Err()
			}
		}
		q.next()
		q.mu.Unlock()
		return nil, ctx.Err()
	}
}
func (q *Queue) release() func() {
	var once sync.Once
	return func() { once.Do(func() { q.mu.Lock(); defer q.mu.Unlock(); q.next() }) }
}
