// Package stackholon isolates tool execution in an on-demand child. The parent
// owns admission and the workspace; the child has no external API credentials.
package stackholon

import (
	"aigateway/internal/agp"
	"aigateway/internal/childproc"
	"aigateway/internal/toolchain"
	"aigateway/internal/toolpolicy"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

const smokeID = 2 // typed limits and telemetry; same-binary IPC

func failed(e error) toolchain.SmokeReport {
	return toolchain.SmokeReport{Issue: e.Error(), Results: []toolchain.Result{}}
}

// SmokeChecked reports a definite outcome only after a validated terminal frame
// and successful holon exit. A probe error is conservatively ambiguous because
// it may describe failed process cleanup. No change to AGP wire format.
func SmokeChecked(ctx context.Context, root, work string, progress func(int, int, string)) (toolchain.SmokeReport, bool) {
	return SmokeCheckedWithLimits(ctx, root, work, toolpolicy.Default(), progress)
}
func SmokeCheckedWithLimits(ctx context.Context, root, work string, limits toolpolicy.Limits, progress func(int, int, string)) (toolchain.SmokeReport, bool) {
	exe, e := os.Executable()
	if e != nil {
		return failed(e), false
	}
	definite := false
	r := smokeTrackedWithLimits(ctx, exe, root, work, limits, progress, &definite)
	return r, definite
}
func smoke(ctx context.Context, exe, root, work string, progress func(int, int, string)) toolchain.SmokeReport {
	return smokeTracked(ctx, exe, root, work, progress, new(bool))
}
func smokeTracked(ctx context.Context, exe, root, work string, progress func(int, int, string), definite *bool) toolchain.SmokeReport {
	return smokeTrackedWithLimits(ctx, exe, root, work, toolpolicy.Default(), progress, definite)
}
func smokeTrackedWithLimits(ctx context.Context, exe, root, work string, limits toolpolicy.Limits, progress func(int, int, string), definite *bool) toolchain.SmokeReport {
	if e := limits.Validate(); e != nil {
		return failed(e)
	}
	if e := ctx.Err(); e != nil {
		return failed(e)
	}
	if !filepath.IsAbs(root) || !filepath.IsAbs(work) || len(root) > 32768 || len(work) > 32768 {
		return failed(fmt.Errorf("invalid toolchain paths"))
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Minute)
	defer cancel()
	l, b, tlsCfg, e := agp.Listen()
	if e != nil {
		return failed(e)
	}
	defer l.Close()
	p, e := childproc.Start(exe, "--stack-holon", b.Encode())
	if e != nil {
		return failed(e)
	}
	defer p.Close()
	conn, ch, e := agp.Accept(ctx, l, b, tlsCfg)
	if e != nil {
		return failed(e)
	}
	_ = l.Close()
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	var req agp.Encoder
	req.PutString(root)
	req.PutString(work)
	toolchain.PutLimits(&req, limits)
	payload, e := req.Bytes()
	if e != nil {
		return failed(e)
	}
	if e = ch.Write(agp.Frame{Kind: agp.Request, Operation: smokeID, Payload: payload}); e != nil {
		return failed(e)
	}
	for count := 0; count <= 20; count++ {
		f, e := ch.Read()
		if e != nil {
			return failed(fmt.Errorf("tool holon disconnected: %w", e))
		}
		if f.Operation != smokeID {
			return failed(fmt.Errorf("unexpected operation"))
		}
		switch f.Kind {
		case agp.Progress:
			d := agp.Decode(f.Payload)
			done, total, name := d.U32(), d.U32(), d.String(256)
			if e = d.End(); e != nil || done > total || total != 19 {
				return failed(fmt.Errorf("invalid progress"))
			}
			if progress != nil {
				progress(int(done), int(total), name)
			}
		case agp.Result:
			r, e := decodeReport(f.Payload)
			if e != nil {
				return failed(e)
			}
			if r.RequestedLimits == nil || *r.RequestedLimits != limits {
				return failed(fmt.Errorf("unexpected tool policy in report"))
			}
			if r.Passed && (r.FilesVerified == 0 || r.Issue != "" || len(r.Results) != 18) {
				return failed(fmt.Errorf("inconsistent successful tool report"))
			}
			if e = p.WaitGracefully(); e != nil {
				return failed(e)
			}
			*definite = true
			for _, result := range r.Results {
				if result.Error != "" || (r.Passed && result.ExitCode != 0) {
					*definite = false
					break
				}
			}
			return r
		default:
			return failed(fmt.Errorf("unexpected tool holon frame"))
		}
	}
	return failed(fmt.Errorf("too many tool holon events"))
}
func Run(input io.Reader) error {
	b, e := agp.ReadBootstrap(input)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	conn, ch, e := agp.Dial(ctx, b)
	if e != nil {
		return e
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	f, e := ch.Read()
	if e != nil {
		return e
	}
	if f.Kind != agp.Request || f.Operation != smokeID {
		return fmt.Errorf("unexpected tool holon request")
	}
	d := agp.Decode(f.Payload)
	root, work := d.String(32768), d.String(32768)
	limits := toolchain.GetLimits(&d)
	if e = d.End(); e != nil {
		return e
	}
	if !filepath.IsAbs(root) || !filepath.IsAbs(work) {
		return fmt.Errorf("invalid toolchain paths")
	}
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	// The only further parent action is disconnect/cancel. No second request.
	go func() { _, _ = ch.Read(); cancel() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	r := toolchain.SmokeWithLimits(ctx, root, work, limits, func(done, total int, name string) {
		var p agp.Encoder
		p.PutU32(uint32(done))
		p.PutU32(uint32(total))
		p.PutString(name)
		payload, err := p.Bytes()
		if err != nil || ch.Write(agp.Frame{Kind: agp.Progress, Operation: smokeID, Payload: payload}) != nil {
			cancel()
		}
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	payload, e := encodeReport(r)
	if e != nil {
		return e
	}
	return ch.Write(agp.Frame{Kind: agp.Result, Operation: smokeID, Payload: payload})
}
