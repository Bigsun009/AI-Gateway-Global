package parallel

import (
	"context"
	"errors"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

func TestProfileMeasuredGainAndBackoff(t *testing.T) {
	if runtime.GOMAXPROCS(0) < 4 {
		t.Skip("requires four logical processors")
	}
	p := New(4)
	p.Observe(10<<20, 100*time.Millisecond)
	if p.Width() != 2 {
		t.Fatal(p.Width())
	}
	p.Observe(10<<20, 60*time.Millisecond)
	if p.Width() != 4 {
		t.Fatal(p.Width())
	}
	p.Observe(10<<20, 61*time.Millisecond)
	if p.Width() != 2 {
		t.Fatal("unprofitable trial", p.Width())
	}
	for range 2 {
		p.Observe(10<<20, 200*time.Millisecond)
	}
	if p.Width() != 1 {
		t.Fatal("no backoff", p.Width())
	}
	for range 5 {
		p.Observe(10<<20, 20*time.Millisecond)
	}
	if p.Width() != 1 {
		t.Fatal("churn", p.Width())
	}
}
func TestBoundedWorkers(t *testing.T) {
	var active, peak atomic.Int32
	var count atomic.Int32
	e := Run(context.Background(), 4, 32, func(i int) error {
		n := active.Add(1)
		defer active.Add(-1)
		for {
			v := peak.Load()
			if n <= v || peak.CompareAndSwap(v, n) {
				break
			}
		}
		time.Sleep(time.Millisecond)
		count.Add(1)
		return nil
	})
	if e != nil || count.Load() != 32 || active.Load() != 0 || peak.Load() > 4 || peak.Load() > int32(runtime.GOMAXPROCS(0)) {
		t.Fatal(e, count.Load(), peak.Load())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if e = Run(ctx, 4, 32, func(int) error { t.Error("cancelled work executed"); return nil }); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
