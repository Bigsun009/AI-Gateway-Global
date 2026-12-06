package desktopctl

import (
	"aigateway/internal/agp"
	"aigateway/internal/childproc"
	"context"
	"fmt"
	"time"
)

// RunGeneration owns one GUI process, verifies its bootstrap and closes its
// process tree on disconnect. The service owner is deliberately not closed.
func (o *Owner) RunGeneration(ctx context.Context, exe string) (bool, error) {
	l, b, tlsCfg, err := agp.Listen()
	if err != nil {
		return false, err
	}
	defer l.Close()
	p, err := childproc.Start(exe, "--gui", b.Encode())
	if err != nil {
		return false, err
	}
	defer p.Close()
	conn, ch, err := agp.Accept(ctx, l, b, tlsCfg)
	if err != nil {
		return false, fmt.Errorf("GUI handshake: %w", err)
	}
	_ = l.Close()
	exit, err := o.Serve(ctx, conn, ch)
	if e := p.WaitGracefully(); e != nil && !exit {
		err = fmt.Errorf("GUI disconnected: %v; process: %w", err, e)
	}
	return exit, err
}

// Shutdown does not release the checkpoint early if a request is draining.
func (o *Owner) Shutdown() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return o.Stop(ctx)
}
