// Package parallel implements bounded logical I/O concurrency. It is not a
// global resource scheduler: the caller supplies the maximum useful width.
package parallel

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"time"
)

// Profile is local to one sequential operation. Explore 1, 2, 4 once using
// comparable batches, retain the last useful width, and back off on sustained
// degradation. No recurring probes or background worker goroutines.
type Profile struct {
	width, ceiling int
	baseline       float64
	baselineBytes  int64
	previous       int
	trial          bool
	settled        bool
	slow           int
}

func New(ceiling int) *Profile {
	ceiling = min(4, max(1, ceiling), runtime.GOMAXPROCS(0))
	if ceiling == 3 {
		ceiling = 2
	}
	return &Profile{width: 1, ceiling: ceiling}
}
func (p *Profile) Width() int { return p.width }

// Observe accepts throughput of completed successful batches, never failures.
// A tiny batch is too noisy to justify increasing parallelism. Measurements
// are per-operation and are not persisted across unrelated workloads.
func (p *Profile) Observe(n int64, elapsed time.Duration) {
	if n < 4<<20 || elapsed < time.Millisecond {
		return
	}
	rate := float64(n) / elapsed.Seconds()
	if p.baseline == 0 {
		p.baseline = rate
		p.baselineBytes = n
		if p.width < p.ceiling {
			p.previous = p.width
			p.width *= 2
			p.trial = true
		} else {
			p.settled = true
		}
		return
	}
	if n < p.baselineBytes/2 || n > p.baselineBytes*2 {
		return
	}
	if p.trial {
		p.trial = false
		if rate >= p.baseline*1.15 {
			p.baseline = rate
			p.baselineBytes = n
			if p.width < p.ceiling {
				p.previous = p.width
				p.width *= 2
				p.trial = true
				return
			}
		} else {
			p.width = p.previous
		}
		p.settled = true
		return
	}
	if p.settled && p.width > 1 {
		if rate < p.baseline*0.75 {
			p.slow++
		} else {
			p.slow = 0
		}
		if p.slow >= 2 {
			p.width /= 2
			p.baseline = 0
			p.slow = 0
			p.ceiling = p.width
			p.settled = false
		}
	}
}

// Run processes a finite batch. At most width workers execute concurrently;
// errors are returned in input order after all workers drain. The caller must
// provide independent operations; workers may not update shared metadata.
func Run(ctx context.Context, width, count int, f func(int) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if count > 32 {
		return fmt.Errorf("parallel batch exceeds 32 entries")
	}
	if count <= 0 {
		return nil
	}
	width = min(max(1, width), 4, count, runtime.GOMAXPROCS(0))
	if width == 1 {
		for i := range count {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := f(i); err != nil {
				return err
			}
		}
		return nil
	}
	errs := make([]error, count)
	var wg sync.WaitGroup
	for w := range width {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := w; i < count; i += width {
				if err := ctx.Err(); err != nil {
					errs[i] = err
					return
				}
				if err := f(i); err != nil {
					errs[i] = err
					return
				}
			}
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return ctx.Err()
}
