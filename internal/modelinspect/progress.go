package modelinspect

import "sync"

// Progress holds actual hashed byte counts for a single inspection session.
// A session is not shared between concurrent operations. No console I/O.
type Progress struct {
	mu          sync.Mutex
	app         *App
	total, done int64
	active      bool
}

func NewProgress(app *App, total int64) *Progress {
	if total < 1 {
		total = 1
	}
	p := &Progress{app: app, total: total, active: true}
	app.Progress = p
	app.Health.ProgressDone = 0
	app.Health.ProgressTotal = total
	return p
}
func (p *Progress) Add(n int64, phase string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.active {
		return
	}
	if n > 0 {
		if n > p.total-p.done {
			p.done = p.total
		} else {
			p.done += n
		}
	}
	p.app.Health.ProgressDone = p.done
	p.app.Health.Phase = phase
	p.app.Health.Operation = phase
	if p.app.onProgress != nil {
		p.app.onProgress(InspectionProgress{"payload_hash", p.done, p.total})
	}
}
func (p *Progress) Complete(phase string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.active {
		return
	}
	// Completion of the payload loop is not proof of full integrity; do not
	// fabricate unread bytes for missing or damaged entries.
	p.active = false
	p.app.Health.Phase = phase
	p.app.Health.Operation = phase
}

func (a *App) byteProgress(phase string, total int64) func(int64) {
	if a.onProgress == nil {
		return nil
	}
	var done int64
	return func(n int64) { done += n; a.onProgress(InspectionProgress{phase, done, total}) }
}
