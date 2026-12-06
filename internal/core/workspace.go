package core

import (
	"aigateway/internal/workspace"
	"fmt"
)

// AttachWorkspace is called once before the service starts accepting requests.
func (c *Core) AttachWorkspace(w *workspace.Catalog, issue error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.workspace = w
	c.workspaceErr = issue
}

// Projects is the sole entry for workspace operations in a serving Core.
// Mutation reserves a maintenance slot; filesystem I/O never holds the Core
// mutex. Other requests fail fast rather than racing an active-project change.
func (c *Core) Projects(cmd workspace.Command) (workspace.Result, error) {
	c.mu.Lock()
	w := c.workspace
	if w == nil {
		issue := c.workspaceErr
		c.mu.Unlock()
		if issue != nil {
			return workspace.Result{}, fmt.Errorf("workspace catalog unavailable: %w", issue)
		}
		return workspace.Result{}, fmt.Errorf("workspace catalog unavailable")
	}
	if cmd.Mutating() {
		if c.state.UIActive || c.state.InferenceActive || c.projectEditing || c.transitioning {
			c.mu.Unlock()
			return workspace.Result{}, ErrBusy
		}
		if c.state.Uncertain {
			c.mu.Unlock()
			return workspace.Result{}, ErrUncertain
		}
		c.projectEditing = true
		c.binding = nil
		c.mu.Unlock()
		c.grants.revoke()
		defer func() { c.mu.Lock(); c.projectEditing = false; c.queue.Notify(); c.mu.Unlock() }()
		return w.Execute(cmd)
	}
	c.mu.Unlock()
	return w.Execute(cmd)
}
