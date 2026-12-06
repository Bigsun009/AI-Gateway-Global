package core

import (
	"aigateway/internal/checkpoint"
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"
)

// TaskContext is a bounded operation identity, never itself a bearer token.
// Ticket-bound requests carry a validated session/parent; legacy routes do not.
// The durable recovery journal is the authority for crash recovery.
type TaskContext struct {
	SessionID       string     `json:"session_id,omitempty"`
	ParentTaskID    string     `json:"parent_task_id,omitempty"`
	ProjectID       string     `json:"project_id,omitempty"`
	PlanOwner       string     `json:"plan_owner,omitempty"`
	ID              string     `json:"id"`
	Route           string     `json:"route"`
	PrincipalClass  string     `json:"principal_class"`
	Binding         string     `json:"binding"`
	Phase           string     `json:"phase"`
	CreatedAt       time.Time  `json:"created_at"`
	Deadline        time.Time  `json:"deadline,omitempty"`
	CancelRequested bool       `json:"cancel_requested,omitempty"`
	FinishedAt      *time.Time `json:"finished_at,omitempty"`
}
type taskSlots struct {
	active   [2]*TaskContext // UI and inference-key request; no additional admission
	cancel   [2]context.CancelFunc
	terminal [2]*TaskContext // only the last terminal record per slot
}
type TaskSnapshot struct {
	Version              int                  `json:"version"`
	Active               []TaskContext        `json:"active"`
	Recent               []TaskContext        `json:"recent"`
	Recovery             string               `json:"recovery"`
	Grant                *GrantStatus         `json:"grant,omitempty"`
	Journal              *checkpoint.Snapshot `json:"journal,omitempty"`
	TransitionInProgress bool                 `json:"transition_in_progress"`
}

func newTask(infer, agent bool, deadline time.Time) (TaskContext, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return TaskContext{}, err
	}
	t := TaskContext{ID: hex.EncodeToString(id[:]), Route: "chat", PrincipalClass: "ui_key", Binding: "session_unverified", Phase: "admitted", CreatedAt: time.Now().UTC(), Deadline: deadline.UTC()}
	if agent {
		t.Route = "external_agent"
	}
	if infer {
		t.Route = "inference_key"
		t.PrincipalClass = "inference_key"
		t.Binding = "standalone_or_legacy_callback_unverified"
	}
	return t, nil
}
func (c *Core) TaskSnapshot() TaskSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := TaskSnapshot{Version: 1, Active: []TaskContext{}, Recent: []TaskContext{}, Recovery: "global_checkpoint_v1", TransitionInProgress: c.transitioning}
	if grant, ok := c.WorkspaceGrantStatus(); ok {
		s.Grant = &grant
	}
	if journal, ok := c.checkpoint.(interface{ Snapshot() checkpoint.Snapshot }); ok {
		v := journal.Snapshot()
		s.Journal = &v
		s.Version = 2
		s.Recovery = "global_checkpoint_v2"
	}
	for _, t := range c.tasks.active {
		if t != nil {
			s.Active = append(s.Active, cloneTask(*t))
		}
	}
	for _, t := range c.tasks.terminal {
		if t != nil {
			s.Recent = append(s.Recent, cloneTask(*t))
		}
	}
	return s
}
func cloneTask(t TaskContext) TaskContext {
	if t.FinishedAt != nil {
		v := *t.FinishedAt
		t.FinishedAt = &v
	}
	return t
}
func (c *Core) markDispatch(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, t := range c.tasks.active {
		if t == nil || t.ID != id {
			continue
		}
		if c.state.Uncertain || c.transitioning || t.CancelRequested || t.Phase != "admitted" || (!t.Deadline.IsZero() && !time.Now().Before(t.Deadline)) {
			return false
		}
		if t.Route == "inference_key" && c.tasks.active[0] != nil && c.tasks.active[0].CancelRequested {
			return false
		}
		if t.Binding == "ticket_bound_agent" {
			b := c.binding
			if c.state.Uncertain || b == nil || b.parent != t.ID || b.session != t.SessionID || !time.Now().Before(b.expires) {
				return false
			}
			// No strict grant is active until the actual dispatch boundary.
			if b.grant && !c.grants.activateTicket(b.session, t.ID) {
				return false
			}
		}
		if t.Binding == "ticket_bound_callback" {
			b := c.binding
			parent := c.tasks.active[0]
			if c.state.Uncertain || b == nil || b.session != t.SessionID || b.parent != t.ParentTaskID || !time.Now().Before(b.expires) || parent == nil || parent.ID != t.ParentTaskID || (parent.Phase != "dispatching" || parent.CancelRequested) {
				return false
			}
		}
		if !c.resources.Dispatch(id, time.Now()) {
			return false
		}
		t.Phase = "dispatching"
		return true
	}
	return false
}
