package core

import "context"

// attachCancel closes the race between admission publication and registration.
func (c *Core) attachCancel(id string, cancel context.CancelFunc) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, t := range c.tasks.active {
		if t != nil && t.ID == id && !t.CancelRequested {
			c.tasks.cancel[i] = cancel
			return true
		}
	}
	return false
}

// RequestCancel is a local cancellation request, NOT evidence of external
// termination. Only verified children are linked. The original task owns
// settlement, and ambiguous execution retains its resource lease.
func (c *Core) RequestCancel(id string) bool {
	if len(id) != 32 {
		return false
	}
	var cancels [2]context.CancelFunc
	c.mu.Lock()
	found := false
	for _, t := range c.tasks.active {
		if t != nil && t.ID == id {
			found = true
			break
		}
	}
	if !found {
		c.mu.Unlock()
		return false
	}
	for i, t := range c.tasks.active {
		if t == nil || (t.ID != id && t.ParentTaskID != id) {
			continue
		}
		t.CancelRequested = true
		cancels[i] = c.tasks.cancel[i]
	}
	// Detach only the matching active grant, never a later grant. Drain is
	// owned by at most one goroutine for the single existing grant.
	c.grants.cancelActiveTask(id)
	c.mu.Unlock()
	for _, cancel := range cancels {
		if cancel != nil {
			cancel()
		}
	}
	return true
}
