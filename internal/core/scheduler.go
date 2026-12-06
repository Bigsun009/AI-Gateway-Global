package core

import (
	"context"
	"errors"
	"time"
)

var ErrQueueWait = errors.New("queued admission ended before dispatch")

type queueContextKey struct{}

func WithQueuedAdmission(ctx context.Context) context.Context {
	return context.WithValue(ctx, queueContextKey{}, true)
}

// Only direct model requests participate. Agent starts and callbacks never wait
// behind a direct request, which could otherwise deadlock its parent agent.
// A busy return is retried only at admission, before any provider dispatch.
func (c *Core) admitScheduled(ctx context.Context, infer, agent bool, deadline time.Time, proof taskProof) (string, func(string) error, error) {
	wait, _ := ctx.Value(queueContextKey{}).(bool)
	if infer || agent || proof != (taskProof{}) {
		if wait {
			return "", nil, ErrInput
		}
		return c.admitBoundTaskSettler(infer, agent, deadline, proof)
	}
	qctx := ctx
	if wait {
		var cancel context.CancelFunc
		qctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	leave, e := c.queue.Enter(qctx, wait)
	if e != nil {
		if wait {
			return "", nil, ErrQueueWait
		}
		if qctx.Err() != nil {
			return "", nil, qctx.Err()
		}
		return "", nil, ErrBusy
	}
	defer leave()
	for {
		if e := qctx.Err(); e != nil {
			if wait {
				return "", nil, ErrQueueWait
			}
			return "", nil, e
		}
		changed := c.queue.Changed()
		id, settle, e := c.admitBoundTaskSettler(false, false, deadline, proof)
		if e == nil && qctx.Err() != nil {
			// Durable admission may have taken longer than the wait budget.
			// No dispatch has occurred; settle the intent before returning.
			if err := settle(""); err != nil {
				return "", nil, err
			}
			if wait {
				return "", nil, ErrQueueWait
			}
			return "", nil, qctx.Err()
		}
		if !wait || !errors.Is(e, ErrBusy) {
			return id, settle, e
		}
		// Wait only on actual ongoing work or transition. If no such activity
		// exists (e.g. transient mutex contention), fail fast rather than spin.
		c.mu.Lock()
		pending := c.state.UIActive || c.state.InferenceActive || c.projectEditing || c.transitioning
		uncertain := c.state.Uncertain
		c.mu.Unlock()
		if uncertain {
			return "", nil, ErrUncertain
		}
		if !pending {
			select {
			case <-changed:
				continue
			default:
				return "", nil, ErrBusy
			}
		}
		select {
		case <-changed:
		case <-qctx.Done():
			return "", nil, ErrQueueWait
		}
	}
}
