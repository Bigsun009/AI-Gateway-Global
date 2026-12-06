// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"time"
)

func NewApp() *App {
	return &App{Health: Health{Started: time.Now(), Phase: "startup", LastCheckpoint: "process created"}}
}

func (a *App) setHealth(phase, op, current, checkpoint string) {
	if phase != "" {
		a.Health.Phase = phase
	}
	if op != "" {
		a.Health.Operation = op
	}
	if current != "" {
		a.Health.Current = current
	}
	if checkpoint != "" {
		a.Health.LastCheckpoint = checkpoint
	}
}
