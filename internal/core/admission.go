package core

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/core/subengine/resource"
	"context"
	"log/slog"
	"sync"
	"time"
)

// State is a bounded admission snapshot. No prompts or secrets.
type State struct {
	UIActive        bool   `json:"ui_active"`
	InferenceActive bool   `json:"inference_active"`
	Uncertain       bool   `json:"uncertain"`
	Reason          string `json:"reason,omitempty"`
	StorageFault    bool   `json:"storage_fault"`
}

func (c *Core) Status() State { c.mu.Lock(); defer c.mu.Unlock(); return c.state }

// persist runs only inside a reserved transition, never under Core.mu.
func (c *Core) persist(next State, change checkpoint.Change) error {
	if c.checkpoint != nil {
		dirty := next.UIActive || next.InferenceActive || next.Uncertain
		change.Dirty = dirty
		var err error
		if journal, ok := c.checkpoint.(interface{ Apply(checkpoint.Change) error }); ok {
			err = journal.Apply(change)
		} else {
			err = c.checkpoint.Save(dirty)
		}
		if err != nil {
			slog.Error("checkpoint write failed", "error", err)
			return ErrStorage
		}
	}
	return nil
}

// fault requires Core.mu.
func (c *Core) fault() {
	c.state.Uncertain = true
	c.state.StorageFault = true
	c.state.Reason = "checkpoint write failed"
}

// endTransition is deferred only after the reservation has been published.
func (c *Core) endTransition() {
	c.mu.Lock()
	c.transitioning = false
	c.transitionMu.Unlock()
	c.queue.Notify()
	c.mu.Unlock()
}

// Recover is an operator acknowledgement, not an upstream cancellation command.
func (c *Core) Recover() error {
	if !c.transitionMu.TryLock() {
		return ErrBusy
	}
	c.mu.Lock()
	if c.state.UIActive || c.state.InferenceActive || c.projectEditing || !c.resources.CanRecover() {
		c.mu.Unlock()
		c.transitionMu.Unlock()
		return ErrBusy
	}
	c.transitioning = true
	c.binding = nil
	c.mu.Unlock()
	defer c.endTransition()
	c.grants.revoke()
	err := c.persist(State{}, checkpoint.Change{Kind: "recover"})
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.fault()
		return err
	}
	if !c.resources.AcknowledgeQuarantine() {
		c.fault()
		return ErrStorage
	}
	c.state = State{}
	return nil
}
func (c *Core) admit(infer, agent bool) (func(string), error) {
	_, release, err := c.admitTask(infer, agent, time.Time{})
	return release, err
}
func (c *Core) admitTask(infer, agent bool, deadline time.Time) (string, func(string), error) {
	return c.admitBoundTask(infer, agent, deadline, taskProof{})
}
func (c *Core) admitBoundTask(infer, agent bool, deadline time.Time, proof taskProof) (string, func(string), error) {
	id, settle, err := c.admitBoundTaskSettler(infer, agent, deadline, proof)
	if err != nil {
		return "", nil, err
	}
	return id, func(reason string) { _ = settle(reason) }, nil
}

// The result belongs to this task's settlement transaction, not a later
// global status snapshot that another request or recovery could change.
func (c *Core) admitBoundTaskSettler(infer, agent bool, deadline time.Time, proof taskProof) (string, func(string) error, error) {
	return c.admitOperation(infer, agent, deadline, proof, "")
}

func (c *Core) admitOperation(infer, agent bool, deadline time.Time, proof taskProof, localRoute string) (string, func(string) error, error) {
	local := localRoute != ""
	if c.offlineRoute != localRoute || (local && (infer || agent || proof != (taskProof{}))) {
		return "", nil, ErrModel
	}
	if err := c.checkHostRAM(); err != nil {
		return "", nil, err
	}
	task, err := newTask(infer, agent, deadline)
	if err != nil {
		return "", nil, err
	}
	budget := routeBudget(infer, agent)
	if local {
		task.Route = localRoute
		task.Binding = "local_operator"
		task.PrincipalClass = "local_operator"
		budget = resource.Budget{}
		if localRoute == "toolchain_smoke" {
			budget[resource.Build] = 1
		} else if localRoute == "model_inspect" {
			budget[resource.Model] = 1
		} else {
			return "", nil, ErrModel
		}
	}
	slot := 0
	if infer {
		slot = 1
	}
	if !c.transitionMu.TryLock() {
		return "", nil, ErrBusy
	}
	c.mu.Lock()
	var denied error
	switch {
	case c.projectEditing:
		denied = ErrBusy
	case c.state.Uncertain:
		denied = ErrUncertain
	case infer && c.tasks.active[0] != nil && c.tasks.active[0].CancelRequested:
		denied = ErrBusy
	case (!infer && c.state.UIActive) || (!agent && c.state.InferenceActive) || (!infer && c.state.InferenceActive):
		denied = ErrBusy
	}
	if denied == nil && !local {
		denied = c.qualifyBinding(&task, infer, agent, proof)
	}
	if denied != nil {
		c.mu.Unlock()
		c.transitionMu.Unlock()
		return "", nil, denied
	}
	if e := c.resources.Reserve(task.ID, task.Deadline, time.Now(), budget); e != nil {
		c.mu.Unlock()
		c.transitionMu.Unlock()
		if e == resource.ErrExpired {
			return "", nil, context.DeadlineExceeded
		}
		return "", nil, ErrBusy
	}
	previous := c.state
	next := previous
	bound := c.binding
	if task.Binding != "ticket_bound_agent" && task.Binding != "ticket_bound_callback" {
		bound = nil
	}
	if !infer {
		next.UIActive = true
	}
	if !agent && !local {
		next.InferenceActive = true
	}
	c.transitioning = true
	c.mu.Unlock()
	defer c.endTransition()
	// The reservation excludes other transitions and project changes. Persist
	// dirty BEFORE activating a grant, publishing admission, or dispatching.
	if err = c.persist(next, checkpoint.Change{Kind: "begin", ID: task.ID, Route: task.Route, Binding: task.Binding, SessionID: task.SessionID, ParentID: task.ParentTaskID, ProjectID: task.ProjectID}); err != nil {
		c.mu.Lock()
		c.fault()
		c.resources.Settle(task.ID, false) // no provider dispatch occurred
		c.mu.Unlock()
		c.grants.revoke()
		return "", nil, err
	}
	// Disk latency may expire a credential while the durable intent is being
	// written. No stale request is sent; close that intent definitively.
	var bindingErr error
	if bound != nil && !time.Now().Before(bound.expires) {
		bindingErr = ErrBinding
	}
	if bindingErr == nil && agent {
		if bound != nil {
			if bound.grant && !c.grants.hasTicket(bound.session) {
				bindingErr = ErrGrant
			}
		} else {
			c.grants.activate(task.ID)
		}
	}
	if bindingErr != nil {
		e := c.persist(previous, checkpoint.Change{Kind: "settle", ID: task.ID})
		c.mu.Lock()
		if agent {
			c.binding = nil
		}
		c.resources.Settle(task.ID, false) // expired ticket, no dispatch
		if e != nil {
			c.fault()
		}
		c.mu.Unlock()
		if agent && bound != nil {
			c.grants.cancelTicket(bound.session)
		}
		if e != nil {
			return "", nil, e
		}
		return "", nil, bindingErr
	}
	c.mu.Lock()
	c.state = next
	if bound != nil {
		if agent {
			bound.parent = task.ID
			bound.start = [32]byte{}
			bound.expires = time.Now().Add(callbackLifetime)
			if !deadline.IsZero() && deadline.Before(bound.expires) {
				bound.expires = deadline
			}
		} else {
			bound.next++
		}
	}
	c.tasks.active[slot] = &task
	c.mu.Unlock()
	var once sync.Once
	var settlementErr error
	return task.ID, func(reason string) error {
		once.Do(func() {
			// Only admitted slots can reach this path; at most two may wait here.
			c.transitionMu.Lock()
			c.mu.Lock()
			c.transitioning = true
			var cancelChild context.CancelFunc
			if bound != nil && c.binding == bound {
				if agent {
					cancelChild = bound.cancelChild
					bound.cancelChild = nil
					bound.child = ""
					c.binding = nil
				} else if bound.child == task.ID {
					bound.cancelChild = nil
					bound.child = ""
				}
			}
			next := c.state
			if !infer {
				next.UIActive = false
			}
			if !agent && !local {
				next.InferenceActive = false
			}
			if reason != "" {
				next.Uncertain = true
				next.Reason = reason
			}
			c.mu.Unlock()
			defer c.endTransition()
			if cancelChild != nil {
				cancelChild()
			}
			// Drain grant operations before releasing admission, without Core.mu.
			if agent || reason != "" {
				c.grants.revoke()
			}
			storageErr := c.persist(next, checkpoint.Change{Kind: "settle", ID: task.ID, Uncertain: reason != ""})
			settlementErr = storageErr
			if storageErr != nil {
				c.grants.revoke()
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			c.state = next
			c.resources.Settle(task.ID, reason != "" || storageErr != nil)
			if storageErr != nil {
				c.fault()
			}
			task.Phase = "settled" // definite end, not necessarily a successful response
			if reason != "" || storageErr != nil {
				task.Phase = "uncertain"
			}
			now := time.Now().UTC()
			task.FinishedAt = &now
			c.tasks.cancel[slot] = nil
			c.tasks.active[slot] = nil
			c.tasks.terminal[slot] = &task
		})
		return settlementErr
	}, nil
}
