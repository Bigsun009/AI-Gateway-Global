package core

import (
	"aigateway/internal/agp"
	"aigateway/internal/devkit"
	"aigateway/internal/workspace"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

var ErrGrant = errors.New("no valid workspace grant")

const grantLifetime = 30 * time.Minute
const maxGrantCalls = 64
const maxGrantOutput = 1 << 20

type GrantStatus struct {
	ID          string    `json:"id"`
	Project     string    `json:"project"`
	Writable    bool      `json:"writable"`
	TaskID      string    `json:"task_id,omitempty"`
	Binding     string    `json:"binding"`
	Active      bool      `json:"active"`
	Expires     time.Time `json:"expires"`
	Calls       int       `json:"calls"`
	OutputBytes int       `json:"output_bytes"`
}
type workspaceScope interface {
	List(string) (workspace.Directory, error)
	Read(string) (string, error)
	WriteNew(string, string) (string, error)
	Close()
}
type grant struct {
	status   GrantStatus
	hash     [32]byte
	scope    workspaceScope
	timer    *time.Timer
	ticket   string
	inFlight chan struct{}
}
type grants struct {
	mu       sync.Mutex
	current  *grant
	closed   bool
	draining chan struct{}
	snapshot atomic.Pointer[GrantStatus]
}

// detachLocked revokes admission immediately; the caller that detached owns
// the drain. Other revokers wait outside the mutex for that same drain.
func (g *grants) detachLocked() (*grant, chan struct{}) {
	if g.current == nil {
		return nil, g.draining
	}
	v := g.current
	if v.timer != nil {
		v.timer.Stop()
	}
	g.current = nil
	g.snapshot.Store(nil)
	g.draining = make(chan struct{})
	return v, g.draining
}
func (g *grants) drain(v *grant, done chan struct{}) {
	if done == nil {
		return
	}
	if v == nil {
		<-done
		return
	}
	// inFlight can only be cleared by its original operation. Capture it under mu.
	g.mu.Lock()
	active := v.inFlight
	g.mu.Unlock()
	if active != nil {
		<-active
	}
	v.scope.Close()
	g.mu.Lock()
	g.draining = nil
	close(done)
	g.mu.Unlock()
}
func (g *grants) revoke() { g.mu.Lock(); v, done := g.detachLocked(); g.mu.Unlock(); g.drain(v, done) }

// cancelActiveTask stops new tool admission immediately, without waiting
// for the single already-running I/O. Settlement waits for the same drain.
func (g *grants) cancelActiveTask(id string) {
	g.mu.Lock()
	if g.current == nil || !g.current.status.Active || g.current.status.TaskID != id {
		g.mu.Unlock()
		return
	}
	v, done := g.detachLocked()
	g.mu.Unlock()
	go g.drain(v, done)
}
func (g *grants) revokeExpired() {
	g.mu.Lock()
	var v *grant
	var done chan struct{}
	if g.current != nil && !time.Now().Before(g.current.status.Expires) {
		v, done = g.detachLocked()
	}
	g.mu.Unlock()
	if v != nil {
		g.drain(v, done)
	}
}
func (g *grants) live() *grant {
	if g.current != nil && time.Now().Before(g.current.status.Expires) {
		return g.current
	}
	return nil
}
func (g *grants) authenticate(token string) *grant {
	v := g.live()
	if v == nil || len(token) != 64 {
		return nil
	}
	h := sha256.Sum256([]byte(token))
	if subtle.ConstantTimeCompare(h[:], v.hash[:]) != 1 {
		return nil
	}
	return v
}
func (g *grants) activate(taskID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if v := g.live(); v != nil && !v.status.Active && v.ticket == "" {
		v.status.Active = true
		v.status.TaskID = taskID
		v.status.Binding = "legacy_local_task_unverified_external"
		g.publish(v)
	}
}

// A ticket can reserve only an existing, not-yet-active grant for its own
// project. Reserved grants can never be activated by legacy chat admission.
func (g *grants) reserveTicket(token, session, project string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	v := g.authenticate(token)
	if v == nil || v.status.Active || v.ticket != "" || project == "" || v.status.Project != project {
		return false
	}
	v.ticket = session
	v.status.Binding = "ticket_pending"
	g.publish(v)
	return true
}
func (g *grants) hasTicket(session string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	v := g.live()
	return v != nil && !v.status.Active && v.ticket == session
}
func (g *grants) activateTicket(session, task string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	v := g.live()
	if v == nil || v.status.Active || v.ticket != session {
		return false
	}
	v.status.Active = true
	v.status.TaskID = task
	v.status.Binding = "ticket_bound_task"
	g.publish(v)
	return true
}
func (g *grants) cancelTicket(session string) {
	g.mu.Lock()
	if g.current == nil || g.current.ticket != session {
		g.mu.Unlock()
		return
	}
	v, done := g.detachLocked()
	g.mu.Unlock()
	g.drain(v, done)
}

// IssueWorkspaceGrant is an owner-only local GUI operation. It grants the
// active project to exactly the next admitted agent chat, not a Hermes Run ID.
func (c *Core) IssueWorkspaceGrant(writable bool) (GrantStatus, string, error) {
	if c.agent == nil {
		return GrantStatus{}, "", ErrGrant
	}
	c.mu.Lock()
	w := c.workspace
	if w == nil {
		c.mu.Unlock()
		return GrantStatus{}, "", ErrGrant
	}
	if c.state.UIActive || c.state.InferenceActive || c.projectEditing || c.transitioning {
		c.mu.Unlock()
		return GrantStatus{}, "", ErrBusy
	}
	if c.state.Uncertain {
		c.mu.Unlock()
		return GrantStatus{}, "", ErrUncertain
	}
	c.projectEditing = true
	c.mu.Unlock()
	defer func() { c.mu.Lock(); c.projectEditing = false; c.queue.Notify(); c.mu.Unlock() }()
	g := &c.grants
	g.revokeExpired()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return GrantStatus{}, "", ErrGrant
	}
	if g.current != nil || g.draining != nil {
		return GrantStatus{}, "", fmt.Errorf("revoke current grant before issuing another")
	}
	id := w.Snapshot().Active
	if id == "" {
		return GrantStatus{}, "", fmt.Errorf("select an active project")
	}
	var secret [32]byte
	var task [16]byte
	if _, e := rand.Read(secret[:]); e != nil {
		return GrantStatus{}, "", e
	}
	if _, e := rand.Read(task[:]); e != nil {
		return GrantStatus{}, "", e
	}
	token := hex.EncodeToString(secret[:])
	taskID := hex.EncodeToString(task[:])
	scope, e := w.OpenScope(id, taskID, writable)
	if e != nil {
		return GrantStatus{}, "", e
	}
	status := GrantStatus{ID: taskID, Project: id, Writable: writable, Binding: "legacy_pending", Expires: time.Now().Add(grantLifetime)}
	g.current = &grant{status: status, hash: sha256.Sum256([]byte(token)), scope: scope}
	v := g.current
	g.publish(v)
	v.timer = time.AfterFunc(grantLifetime, func() {
		g.mu.Lock()
		if g.current != v {
			g.mu.Unlock()
			return
		}
		old, done := g.detachLocked()
		g.mu.Unlock()
		g.drain(old, done)
	})
	return status, token, nil
}
func (c *Core) RevokeWorkspaceGrant() { c.grants.revoke() }
func (g *grants) publish(v *grant)    { st := v.status; g.snapshot.Store(&st) }
func (c *Core) CloseWorkspaceGrants() {
	g := &c.grants
	g.mu.Lock()
	g.closed = true
	v, done := g.detachLocked()
	g.mu.Unlock()
	g.drain(v, done)
}
func (c *Core) WorkspaceGrantStatus() (GrantStatus, bool) {
	v := c.grants.snapshot.Load()
	if v == nil || !time.Now().Before(v.Expires) {
		return GrantStatus{}, false
	}
	return *v, true
}
func (c *Core) AuthorizeWorkspace(token string) bool {
	_, ok := c.WorkspacePermissions(token)
	return ok
}

func (c *Core) WorkspacePermissions(token string) (writable, ok bool) {
	g := &c.grants
	g.mu.Lock()
	defer g.mu.Unlock()
	v := g.authenticate(token)
	if v == nil {
		return false, false
	}
	return v.status.Writable, true
}

// Tool operations cannot name a project, issue permissions or change scope.
// Calls are serialized and bounded for the life of this in-memory grant.
func (c *Core) WorkspaceTool(token, name, path, content string) (any, error) {
	return c.WorkspaceToolContext(context.Background(), token, name, path, content)
}

func (c *Core) WorkspaceToolContext(ctx context.Context, token, name, path, content string) (any, error) {
	g := &c.grants
	g.mu.Lock()
	v := g.authenticate(token)
	if v == nil || !v.status.Active {
		g.mu.Unlock()
		return nil, ErrGrant
	}
	if v.inFlight != nil {
		g.mu.Unlock()
		return nil, ErrBusy
	}
	if v.status.Calls >= maxGrantCalls {
		g.mu.Unlock()
		return nil, fmt.Errorf("task tool call limit reached")
	}
	v.status.Calls++
	switch name {
	case "list_files", "read_text", "stack_recommendations", "stack_task_context", "workspace_info",
		devkit.AgentInventory, devkit.AgentComponent, devkit.AgentVerify:
	case "write_result":
		if !v.status.Writable {
			g.publish(v)
			g.mu.Unlock()
			return nil, fmt.Errorf("write permission not granted")
		}
		if len(content) > workspace.MaxOutput || v.status.OutputBytes+len(content) > maxGrantOutput {
			g.publish(v)
			g.mu.Unlock()
			return nil, fmt.Errorf("task output limit reached")
		}
		v.status.OutputBytes += len(content)
	default:
		g.publish(v)
		g.mu.Unlock()
		return nil, fmt.Errorf("unknown workspace tool")
	}
	taskID := v.status.TaskID
	active := make(chan struct{})
	v.inFlight = active
	g.publish(v)
	g.mu.Unlock()
	defer func() { g.mu.Lock(); v.inFlight = nil; close(active); g.mu.Unlock() }()
	switch name {
	case devkit.AgentInventory, devkit.AgentComponent, devkit.AgentVerify:
		return devkit.InspectConnection(ctx).AgentTool(ctx, name, path)
	case "workspace_info":
		if path != "" || content != "" {
			return nil, fmt.Errorf("workspace_info takes no arguments")
		}
		if s, ok := v.scope.(interface {
			StorageInfo() (workspace.StorageInfo, error)
		}); ok {
			return s.StorageInfo()
		}
		return nil, fmt.Errorf("workspace info unavailable")
	case "stack_recommendations":
		// The argument is a curated profile ID, never a path. Same grant,
		// call limit and serialization as workspace tools. No writes.
		return devkit.QueryContextualProfile(ctx, path, c.taskStackInput(taskID))
	case "stack_task_context":
		if path != "" || content != "" {
			return nil, fmt.Errorf("stack task context takes no arguments")
		}
		return devkit.QueryTaskAdvice(ctx, c.taskStackInput(taskID))
	case "list_files":
		return v.scope.List(path)
	case "read_text":
		text, err := v.scope.Read(path)
		if err != nil {
			return nil, err
		}
		return agp.NewText(v.status.Project, path, text), nil
	default:
		return v.scope.WriteNew(path, content)
	}
}
