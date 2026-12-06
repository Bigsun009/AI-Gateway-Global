package desktopctl

import (
	"aigateway/internal/adapter"
	"aigateway/internal/agp"
	"aigateway/internal/components"
	"aigateway/internal/config"
	"aigateway/internal/devkit"
	"aigateway/internal/toolchain"
	"aigateway/internal/workspace"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

// Serve handles a single authenticated GUI generation. One in-flight command,
// with a separate cancellation frame. Disconnect cancels only GUI operations.
func (o *Owner) Serve(ctx context.Context, conn net.Conn, ch *agp.Channel) (bool, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	frames := make(chan agp.Frame, 1)
	readErr := make(chan error, 1)
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		for {
			f, e := ch.Read()
			if e != nil {
				readErr <- e
				return
			}
			select {
			case frames <- f:
			case <-ctx.Done():
				return
			}
		}
	}()
	defer func() { cancel(); conn.Close(); <-readerDone }()
	var last uint64
	for {
		_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
		var f agp.Frame
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case e := <-readErr:
			return false, e
		case f = <-frames:
		}
		if f.Kind == agp.Cancel && f.Operation == last && len(f.Payload) == 0 {
			continue
		}
		if f.Kind != agp.Request || f.Operation == 0 || f.Operation <= last {
			return false, fmt.Errorf("invalid GUI request")
		}
		last = f.Operation
		_ = conn.SetReadDeadline(time.Time{})
		q, qcancel := context.WithTimeout(ctx, 13*time.Minute)
		type reply struct {
			b     []byte
			exit  bool
			err   error
			fatal bool
		}
		done := make(chan reply, 1)
		go func() {
			defer func() {
				if recover() != nil {
					done <- reply{err: fmt.Errorf("GUI operation panic; result unknown"), fatal: true}
				}
			}()
			b, exit, e := o.execute(q, f.Payload, func(n, total int, name string) {
				var p agp.Encoder
				p.PutU32(uint32(n))
				p.PutU32(uint32(total))
				p.PutString(name)
				v, er := p.Bytes()
				if er != nil || writeFrame(conn, ch, agp.Frame{Kind: agp.Progress, Operation: f.Operation, Payload: v}) != nil {
					qcancel()
				}
			})
			done <- reply{b: b, exit: exit, err: e}
		}()
		var r reply
		for waiting := true; waiting; {
			select {
			case r = <-done:
				waiting = false
			case x := <-frames:
				if x.Kind != agp.Cancel || x.Operation != last || len(x.Payload) != 0 {
					qcancel()
					conn.Close()
					<-done
					return false, fmt.Errorf("overlapping GUI request")
				}
				qcancel()
			case er := <-readErr:
				qcancel()
				conn.Close()
				r = <-done
				return r.exit, er
			case <-ctx.Done():
				qcancel()
				conn.Close()
				r = <-done
				return r.exit, ctx.Err()
			}
		}
		qcancel()
		if r.fatal {
			return false, r.err
		}
		var e agp.Encoder
		msg := ""
		if r.err != nil {
			msg = r.err.Error()
			if len(msg) > 32768 {
				msg = "GUI operation failed (oversize error)"
			}
		}
		e.PutString(msg)
		e.PutBytes(r.b)
		b, er := e.Bytes()
		if er != nil {
			var fallback agp.Encoder
			fallback.PutString("GUI result exceeds AGP frame limit")
			fallback.PutBytes(nil)
			b, _ = fallback.Bytes()
		}
		if er = writeFrame(conn, ch, agp.Frame{Kind: agp.Result, Operation: last, Payload: b}); er != nil {
			return r.exit, er
		}
		if r.exit {
			return true, nil
		}
	}
}
func writeFrame(c net.Conn, ch *agp.Channel, f agp.Frame) error {
	_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	e := ch.Write(f)
	_ = c.SetWriteDeadline(time.Time{})
	return e
}

type Client struct {
	conn   net.Conn
	ch     *agp.Channel
	mu     sync.Mutex
	seq    uint64
	closed bool
}

func NewClient(c net.Conn, ch *agp.Channel) *Client { return &Client{conn: c, ch: ch} }
func Connect(input io.Reader) (*Client, error) {
	b, e := agp.ReadBootstrap(input)
	if e != nil {
		return nil, e
	}
	c, ch, e := agp.Dial(context.Background(), b)
	if e != nil {
		return nil, e
	}
	return NewClient(c, ch), nil
}
func (c *Client) Close() { _ = c.conn.Close() }
func (c *Client) call(ctx context.Context, op uint32, put func(*agp.Encoder), get func(*agp.Decoder), progress func(int, int, string)) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.callLocked(ctx, op, put, get, progress)
}
func (c *Client) callLocked(ctx context.Context, op uint32, put func(*agp.Encoder), get func(*agp.Decoder), progress func(int, int, string)) error {
	if c.closed {
		return fmt.Errorf("GUI connection closed")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var e agp.Encoder
	e.PutU32(op)
	if put != nil {
		put(&e)
	}
	b, err := e.Bytes()
	if err != nil {
		return err
	}
	c.seq++
	id := c.seq
	fail := func(e error) error { c.closed = true; c.conn.Close(); return e }
	if err = writeFrame(c.conn, c.ch, agp.Frame{Kind: agp.Request, Operation: id, Payload: b}); err != nil {
		return fail(err)
	}
	_ = c.conn.SetReadDeadline(time.Now().Add(13*time.Minute + 5*time.Second))
	canceled := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(canceled)
		_ = writeFrame(c.conn, c.ch, agp.Frame{Kind: agp.Cancel, Operation: id})
		_ = c.conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	})
	defer func() {
		if !stop() {
			<-canceled
		}
		_ = c.conn.SetReadDeadline(time.Time{})
	}()
	for count := 0; count <= 32; count++ {
		f, er := c.ch.Read()
		if er != nil {
			return fail(er)
		}
		if f.Operation != id {
			return fail(fmt.Errorf("unexpected GUI response operation"))
		}
		d := agp.Decode(f.Payload)
		switch f.Kind {
		case agp.Progress:
			n, t, name := d.U32(), d.U32(), d.String(256)
			validTotal := t == 19
			if op == opRegisterLocalModel || op == opRegisterLocalRuntime || op == opMatchLocalRuntime || op == opProbeLocalRuntimeVersion {
				validTotal = t == 100
			}
			if op == opDevKitCheck {
				validTotal = t > 0 && t <= devkit.CheckVersionLimit
			}
			if d.End() != nil || !validTotal || n > t || progress == nil {
				return fail(fmt.Errorf("invalid GUI progress"))
			}
			progress(int(n), int(t), name)
		case agp.Result:
			msg := d.String(32768)
			raw := d.Bytes(agp.MaxPayload)
			if er = d.End(); er != nil {
				return fail(er)
			}
			if msg != "" {
				return fmt.Errorf("%s", msg)
			}
			v := agp.Decode(raw)
			if get != nil {
				get(&v)
			}
			if er = v.End(); er != nil {
				return fail(er)
			}
			return nil
		default:
			return fail(fmt.Errorf("invalid GUI response kind"))
		}
	}
	return fail(fmt.Errorf("too many GUI progress frames"))
}
func (c *Client) Status() (Status, error) {
	var v Status
	q, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := c.call(q, opStatus, nil, func(d *agp.Decoder) { v = getStatus(d) }, nil)
	return v, err
}
func (c *Client) Poll() (Status, bool, error) {
	if !c.mu.TryLock() {
		return Status{}, false, nil
	}
	defer c.mu.Unlock()
	var v Status
	q, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := c.callLocked(q, opStatus, nil, func(d *agp.Decoder) { v = getStatus(d) }, nil)
	return v, true, err
}
func (c *Client) Start(raw []byte) (Status, error) {
	var v Status
	err := c.short(opStart, func(e *agp.Encoder) { e.PutBytes(raw) }, func(d *agp.Decoder) { v = getStatus(d) })
	return v, err
}
func (c *Client) Stop() (Status, error) {
	var v Status
	err := c.short(opStop, nil, func(d *agp.Decoder) { v = getStatus(d) })
	return v, err
}
func (c *Client) Exit() error { return c.short(opExit, nil, func(d *agp.Decoder) { _ = getStatus(d) }) }
func (c *Client) Load() (Form, error) {
	var v Form
	err := c.short(opLoad, nil, func(d *agp.Decoder) { v = getForm(d) })
	return v, err
}
func (c *Client) Save(r config.Runtime, raw []byte) error {
	return c.short(opSave, func(e *agp.Encoder) { putRuntime(e, r); e.PutBool(raw != nil); e.PutBytes(raw) }, nil)
}
func (c *Client) Inspect(r config.Runtime, prepare bool) (InspectionView, error) {
	var v InspectionView
	err := c.short(opInspect, func(e *agp.Encoder) { e.PutBool(prepare); putRuntime(e, r) }, func(d *agp.Decoder) { v = getInspectionView(d) })
	return v, err
}
func (c *Client) InspectRun(id string) (adapter.RunState, error) {
	var v adapter.RunState
	err := c.short(opRun, func(e *agp.Encoder) { e.PutString(id) }, func(d *agp.Decoder) { v = getRunState(d) })
	return v, err
}
func (c *Client) Recover() error { return c.short(opRecover, nil, nil) }
func (c *Client) Projects(cmd workspace.Command) (workspace.Result, error) {
	var v workspace.Result
	err := c.short(opProjects, func(e *agp.Encoder) { putCommand(e, cmd) }, func(d *agp.Decoder) { v = getProjectResult(d) })
	return v, err
}
func (c *Client) Grant(w bool) (string, error) {
	var v string
	err := c.short(opGrant, func(e *agp.Encoder) { e.PutBool(w) }, func(d *agp.Decoder) { v = d.String(64) })
	return v, err
}
func (c *Client) Revoke() error { return c.short(opRevoke, nil, nil) }
func (c *Client) Discover() (components.Report, error) {
	var v components.Report
	err := c.short(opDiscover, nil, func(d *agp.Decoder) { v = getReport(d) })
	return v, err
}
func (c *Client) Launch(app components.App, target, base string) (string, error) {
	var v string
	err := c.short(opLaunch, func(e *agp.Encoder) { e.PutString(string(app)); e.PutString(target); e.PutString(base) }, func(d *agp.Decoder) { v = d.String(32768) })
	return v, err
}
func (c *Client) Smoke(ctx context.Context, root string, p func(int, int, string)) (toolchain.SmokeReport, error) {
	var v toolchain.SmokeReport
	err := c.call(ctx, opSmoke, func(e *agp.Encoder) { e.PutString(root) }, func(d *agp.Decoder) { v = toolchain.GetSmokeReport(d) }, p)
	return v, err
}
func (c *Client) short(op uint32, p func(*agp.Encoder), g func(*agp.Decoder)) error {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	return c.call(ctx, op, p, g, nil)
}

func (c *Client) DevKit() (devkit.Report, error) {
	var r devkit.Report
	err := c.short(opDevKit, nil, func(d *agp.Decoder) { r = devkit.Get(d) })
	return r, err
}

func (c *Client) DevKitLocation(path string) (root, issue string, err error) {
	err = c.short(opDevKitLocation, func(e *agp.Encoder) { e.PutString(path) }, func(d *agp.Decoder) {
		root = d.String(devkit.LocationLimit)
		issue = d.String(devkit.LocationLimit)
	})
	return
}

func (c *Client) ConnectDevKit(path string) (devkit.Connection, error) {
	var v devkit.Connection
	err := c.short(opDevKitConnection, func(e *agp.Encoder) { e.PutString(path) }, func(d *agp.Decoder) {
		err := json.Unmarshal(d.Bytes(devkit.ConnectionLimit), &v)
		d.Require(err == nil, "invalid DevKit connection report")
	})
	return v, err
}

func (c *Client) CheckDevKit(ctx context.Context, progress func(int, int, string)) (devkit.CheckReport, error) {
	var r devkit.CheckReport
	err := c.call(ctx, opDevKitCheck, nil, func(d *agp.Decoder) {
		r = getDevKitCheck(d)
	}, progress)
	return r, err
}

// GPUView is an explicit, read-only request to the existing Core sampler.
func (c *Client) GPUView() (GPUView, error) {
	var v GPUView
	err := c.short(opGPUView, nil, func(d *agp.Decoder) { v = getGPUView(d) })
	return v, err
}
