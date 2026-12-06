package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"time"
)

var ErrBinding = errors.New("invalid, expired or unbound task credential")

const ticketLifetime = 5 * time.Minute
const callbackLifetime = 30 * time.Minute
const maxCallbacks = 64

// AgentTicket is returned only to an authenticated UI client. Delivery to an
// external agent is explicit; credentials are never forwarded by the gateway.
// This is possession-based session binding, not human/multiuser identity.
type AgentTicket struct {
	SessionID     string    `json:"session_id"`
	StartToken    string    `json:"start_token"`
	CallbackToken string    `json:"callback_token"`
	Expires       time.Time `json:"start_expires"`
	MaxCallbacks  int       `json:"max_callbacks"`
	ProjectID     string    `json:"project_id,omitempty"`
}
type agentBinding struct {
	session, project, parent string
	start, callback          [32]byte
	expires                  time.Time
	next                     uint64
	grant                    bool
	child                    string
	cancelChild              context.CancelFunc
}
type taskProof struct {
	start, callback string
	seq             uint64
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	return hex.EncodeToString(b), nil
}
func matches(secret string, hash [32]byte) bool {
	if len(secret) != 64 {
		return false
	}
	h := sha256.Sum256([]byte(secret))
	return subtle.ConstantTimeCompare(h[:], hash[:]) == 1
}

// IssueAgentTicket reserves one pending session. Optional grantToken is an
// already owner-issued MCP capability, not authority to create new grants.
func (c *Core) IssueAgentTicket(grantToken string) (AgentTicket, error) {
	if c.agent == nil {
		return AgentTicket{}, ErrModel
	}
	if !c.transitionMu.TryLock() {
		return AgentTicket{}, ErrBusy
	}
	c.mu.Lock()
	if c.state.Uncertain {
		c.mu.Unlock()
		c.transitionMu.Unlock()
		return AgentTicket{}, ErrUncertain
	}
	if c.state.UIActive || c.state.InferenceActive || c.projectEditing {
		c.mu.Unlock()
		c.transitionMu.Unlock()
		return AgentTicket{}, ErrBusy
	}
	old := c.binding
	if old != nil && time.Now().Before(old.expires) {
		c.mu.Unlock()
		c.transitionMu.Unlock()
		return AgentTicket{}, ErrBusy
	}
	c.binding = nil
	c.transitioning = true
	w := c.workspace
	c.mu.Unlock()
	defer c.endTransition()
	if old != nil && old.grant {
		c.grants.cancelTicket(old.session)
	}
	session, e := randomHex(16)
	if e != nil {
		return AgentTicket{}, e
	}
	start, e := randomHex(32)
	if e != nil {
		return AgentTicket{}, e
	}
	callback, e := randomHex(32)
	if e != nil {
		return AgentTicket{}, e
	}
	project := ""
	if w != nil {
		project = w.Snapshot().Active
	}
	if grantToken != "" {
		if !c.grants.reserveTicket(grantToken, session, project) {
			return AgentTicket{}, ErrGrant
		}
	}
	expires := time.Now().UTC().Add(ticketLifetime)
	c.mu.Lock()
	c.binding = &agentBinding{session: session, project: project, start: sha256.Sum256([]byte(start)), callback: sha256.Sum256([]byte(callback)), expires: expires, next: 1, grant: grantToken != ""}
	c.mu.Unlock()
	return AgentTicket{session, start, callback, expires, maxCallbacks, project}, nil
}

// qualifyBinding runs with Core.mu and transition reservation, before any
// durable intent, admission or provider dispatch. Legacy callbacks cannot
// enter a verified session. A sequence is consumed only on admission.
func (c *Core) qualifyBinding(t *TaskContext, infer, agent bool, p taskProof) error {
	b := c.binding
	switch {
	case p.start != "":
		if !agent || infer || p.callback != "" || p.seq != 0 || b == nil || b.parent != "" || !time.Now().Before(b.expires) || !matches(p.start, b.start) {
			return ErrBinding
		}
		t.SessionID = b.session
		t.ProjectID = b.project
		t.PlanOwner = "external_agent"
		t.Binding = "ticket_bound_agent"
	case p.callback != "" || p.seq != 0:
		if !infer || agent || b == nil || b.parent == "" || !time.Now().Before(b.expires) || !matches(p.callback, b.callback) || p.seq != b.next || p.seq > maxCallbacks {
			return ErrBinding
		}
		parent := c.tasks.active[0]
		if parent == nil || parent.ID != b.parent || parent.Phase != "dispatching" || parent.CancelRequested || parent.SessionID != b.session {
			return ErrBinding
		}
		t.SessionID = b.session
		t.ProjectID = b.project
		t.PlanOwner = "external_agent"
		t.ParentTaskID = b.parent
		if t.Deadline.IsZero() || b.expires.Before(t.Deadline) {
			t.Deadline = b.expires.UTC()
		}
		t.Binding = "ticket_bound_callback"
	case infer && b != nil && b.parent != "":
		return ErrBinding
	case agent && b != nil && b.parent == "" && time.Now().Before(b.expires):
		return ErrBinding
	case infer && !c.state.UIActive:
		t.Binding = "standalone_inference"
	}
	return nil
}

// Attach a cancellation scope to the one admitted strict callback. Parent
// settlement cancels it; cancellation is not proof of upstream termination.
func (c *Core) callbackContext(ctx context.Context, id string) (context.Context, context.CancelFunc, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.tasks.active[1]
	b := c.binding
	if t == nil || t.ID != id || t.Binding != "ticket_bound_callback" || t.CancelRequested || b == nil || b.parent != t.ParentTaskID || b.session != t.SessionID || !time.Now().Before(b.expires) || b.child != "" {
		return ctx, nil, ErrBinding
	}
	derived, cancel := context.WithDeadline(ctx, t.Deadline)
	b.child = id
	b.cancelChild = cancel
	return derived, cancel, nil
}
