package gpu

import (
	"aigateway/internal/agp"
	"aigateway/internal/childproc"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"sync"
	"time"
)

const sampleTTL = 5 * time.Second
const probeTimeout = 5 * time.Second

// Fresh is an observation quality gate, not a resource reservation.
// A future, missing or expired timestamp cannot become placement evidence.
func Fresh(observed, now time.Time) bool {
	return !observed.IsZero() && !observed.After(now) && now.Sub(observed) <= sampleTTL
}

var errUnconfirmedExit = errors.New("GPU probe exit unconfirmed")

type Snapshot struct {
	Version    int       `json:"version"`
	ObservedAt time.Time `json:"observed_at"`
	Report
	Policy string `json:"policy"`
}
type Sampler struct {
	mu       sync.Mutex
	cached   Snapshot
	cachedAt time.Time
	blocked  bool
	read     func(context.Context) (Report, error)
}

func New() *Sampler { return &Sampler{read: probe} }
func (s *Sampler) Sample(ctx context.Context) Snapshot {
	// One request can own a probe. No queue or new goroutine on contention.
	if !s.mu.TryLock() {
		return snapshot(empty("busy", "probe"), time.Now())
	}
	defer s.mu.Unlock()
	if s.blocked {
		return snapshot(empty("probe_exit_unconfirmed", "probe"), time.Now())
	}
	if ctx.Err() != nil {
		return snapshot(empty("cancelled", "probe"), time.Now())
	}
	if !s.cachedAt.IsZero() && time.Since(s.cachedAt) < sampleTTL {
		v := s.cached
		v.Report = clone(v.Report)
		return v
	}
	r, err := s.read(ctx)
	if errors.Is(err, errUnconfirmedExit) {
		s.blocked = true
		return snapshot(empty("probe_exit_unconfirmed", "probe"), time.Now())
	}
	if ctx.Err() != nil {
		// A disconnected client must not bypass the launch cooldown.
		s.cachedAt = time.Now()
		s.cached = snapshot(empty("probe_cancelled", "probe"), s.cachedAt)
		return snapshot(empty("cancelled", "probe"), s.cachedAt)
	}
	if err != nil || r.validate() != nil {
		r = empty("probe_failed", "probe")
	}
	s.cachedAt = time.Now()
	s.cached = snapshot(clone(r), s.cachedAt)
	v := s.cached
	v.Report = clone(v.Report)
	return v
}
func snapshot(r Report, t time.Time) Snapshot {
	return Snapshot{1, t.UTC(), r, "observation_only_not_a_resource_limit"}
}
func probe(ctx context.Context) (Report, error) {
	if runtime.GOOS != "windows" {
		return observeDriver(), nil
	}
	exe, err := os.Executable()
	if err != nil {
		return Report{}, err
	}
	return probeWithExe(ctx, exe)
}
func probeWithExe(ctx context.Context, exe string) (result Report, resultErr error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	l, b, tlsCfg, err := agp.Listen()
	if err != nil {
		return Report{}, err
	}
	defer l.Close()
	p, err := childproc.Start(exe, "--gpu-probe", b.Encode())
	if err != nil {
		return Report{}, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if !p.StopWithin(cleanup) {
			result = Report{}
			resultErr = errUnconfirmedExit
		}
	}()
	conn, ch, err := agp.Accept(ctx, l, b, tlsCfg)
	if err != nil {
		return Report{}, err
	}
	defer conn.Close()
	_ = l.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	if err = ch.Write(agp.Frame{Kind: agp.Request, Operation: operation}); err != nil {
		return Report{}, err
	}
	f, err := ch.Read()
	if err != nil {
		return Report{}, err
	}
	if f.Kind != agp.Result || f.Operation != operation {
		return Report{}, fmt.Errorf("invalid GPU probe result")
	}
	r, err := decode(f.Payload)
	if err != nil {
		return Report{}, err
	}
	if err = p.WaitContext(ctx); err != nil {
		return Report{}, err
	}
	if err = ctx.Err(); err != nil {
		return Report{}, err
	}
	return r, nil
}

// Run is a private read-only child role. No driver call until authenticated
// AGP bootstrap and an exact empty request. No filesystem/network credentials.
func Run(input io.Reader) error {
	b, err := agp.ReadBootstrap(input)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	conn, ch, err := agp.Dial(ctx, b)
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	f, err := ch.Read()
	if err != nil {
		return err
	}
	if f.Kind != agp.Request || f.Operation != operation || len(f.Payload) != 0 {
		return fmt.Errorf("invalid GPU probe request")
	}
	r := observeDriver()
	payload, err := encode(r)
	if err != nil {
		return err
	}
	return ch.Write(agp.Frame{Kind: agp.Result, Operation: operation, Payload: payload})
}
