package desktopctl

import (
	"aigateway/internal/agp"
	"aigateway/internal/components"
	"aigateway/internal/config"
	"aigateway/internal/core"
	"aigateway/internal/core/subengine/telemetry"
	"aigateway/internal/core/subengine/telemetry/gpu"
	"aigateway/internal/devkit"
	"aigateway/internal/service"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

// Owner lives for the whole Core process, not for one GUI generation. GUI
// disconnect never calls Stop. Mutations from the private session are serial.
type Owner struct {
	serial        uint64
	idleTelemetry *telemetry.Sampler
	idleGPU       *gpu.Sampler
	activeForm    Form
	activeRoot    string
	path          string
	mu            sync.Mutex
	srv           *service.Server
	cancel        context.CancelFunc
	done          chan struct{}
	issue         string
	Show          func() bool
}

func NewOwner(path string) *Owner {
	return &Owner{path: path, idleTelemetry: telemetry.New(), idleGPU: gpu.New()}
}
func (o *Owner) current() *service.Server { o.mu.Lock(); defer o.mu.Unlock(); return o.srv }
func (o *Owner) Status() Status {
	o.mu.Lock()
	s := o.srv
	issue := o.issue
	o.serial++
	serial := o.serial
	o.mu.Unlock()
	v := Status{Serial: serial, Running: s != nil, Issue: issue}
	if o.Show != nil {
		v.Show = o.Show()
	}
	if s != nil {
		v.MCPURL = s.MCPURL
		v.State = s.Core.Status()
		v.Health = s.Core.TransportHealth()
		v.Grant, v.HasGrant = s.Core.WorkspaceGrantStatus()
		v.Dashboard = dashboard(s.Core.Telemetry())
	} else {
		v.Dashboard = dashboard(o.idleTelemetry.Sample())
	}
	return v
}
func readRaw(p string) ([]byte, error) {
	f, e := os.Open(p)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 65537))
	if e == nil && len(b) > 65536 {
		return nil, fmt.Errorf("config exceeds 64 KiB")
	}
	return b, e
}
func (o *Owner) Start(expected []byte) error {
	if err := o.start(expected); err != nil {
		return err
	}
	c, err := config.Decode(expected)
	if err == nil && c.AutoLaunch {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		for _, v := range []struct {
			app          components.App
			target, base string
		}{{components.Unsloth, c.UnslothLaunch, c.Unsloth.BaseURL}, {components.Hermes, c.HermesLaunch, c.Hermes.BaseURL}} {
			if v.target == "" {
				continue
			}
			_, err := service.OpenComponent(ctx, v.app, v.target, v.base)
			if err != nil {
				o.mu.Lock()
				o.issue = fmt.Sprintf("Автозапуск %s: %v", v.app, err)
				o.mu.Unlock()
			}
		}
	}
	return nil
}

// AutoStart runs once for a fresh parent process, never after GUI restart.
func (o *Owner) AutoStart() {
	raw, err := readRaw(o.path)
	if os.IsNotExist(err) {
		return
	}
	if err == nil {
		err = o.Start(raw)
	}
	if err != nil {
		o.mu.Lock()
		o.issue = err.Error()
		o.mu.Unlock()
	}
}
func (o *Owner) start(expected []byte) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.srv != nil {
		return fmt.Errorf("API already running")
	}
	raw, e := readRaw(o.path)
	if e != nil {
		return e
	}
	if !bytes.Equal(raw, expected) {
		return fmt.Errorf("configuration changed externally; reload")
	}
	c, e := config.Decode(raw)
	if e != nil {
		return e
	}
	r, e := config.Resolve(c)
	if e != nil {
		return e
	}
	s, e := service.OpenWithObservation(o.path, r, o.idleTelemetry, o.idleGPU)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	o.srv = s
	o.activeForm = Form{Exists: true, Raw: raw, Keys: [4]string{r.UIKey, r.InferenceKey, r.UnslothKey, r.HermesKey}}
	o.activeRoot = r.MSYS2Root
	o.cancel = cancel
	o.done = done
	o.issue = ""
	go func() {
		e := s.Run(ctx)
		o.mu.Lock()
		if e != nil {
			o.issue = e.Error()
		}
		o.srv = nil
		o.activeForm = Form{}
		o.activeRoot = ""
		o.cancel = nil
		close(done)
		o.mu.Unlock()
	}()
	return nil
}
func (o *Owner) Stop(ctx context.Context) error {
	o.mu.Lock()
	cancel, done := o.cancel, o.done
	o.mu.Unlock()
	if cancel == nil {
		return nil
	}
	cancel()
	select {
	case <-done:
		o.mu.Lock()
		defer o.mu.Unlock()
		if o.issue != "" {
			return fmt.Errorf("%s", o.issue)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (o *Owner) form() (Form, error) {
	o.mu.Lock()
	if o.srv != nil {
		f := o.activeForm
		o.mu.Unlock()
		return f, nil
	}
	o.mu.Unlock()
	f := Form{}
	raw, e := readRaw(o.path)
	names := []string{"GATEWAY_UI_KEY", "GATEWAY_INFER_KEY", "UNSLOTH_API_KEY", "HERMES_API_KEY"}
	var c config.Config
	if e == nil {
		f.Exists = true
		f.Raw = raw
		c, e = config.Decode(raw)
		if e != nil {
			return f, nil
		}
		names = []string{c.UIKeyEnv, c.InferenceKeyEnv, c.Unsloth.KeyEnv, c.Hermes.KeyEnv}
	} else if !os.IsNotExist(e) {
		return f, e
	}
	if c.ProtectedKeys != "" {
		k, e := config.Unprotect(c.ProtectedKeys)
		if e != nil {
			f.KeyIssue = e.Error()
		} else {
			for i, n := range names {
				f.Keys[i] = k[n]
			}
		}
	} else {
		for i, n := range names {
			f.Keys[i] = os.Getenv(n)
		}
	}
	return f, nil
}

// execute returns a schema-specific binary result. Decode is completed before
// dispatch; malformed/trailing data cannot cause a state-changing operation.
func (o *Owner) execute(ctx context.Context, payload []byte, progress func(int, int, string)) (out []byte, exit bool, err error) {
	d := agp.Decode(payload)
	op := d.U32()
	var e agp.Encoder
	switch op {
	case opModelDirectory, opLocalModels, opRegisterLocalModel, opLocalModelPlan, opLocalRuntimes, opRegisterLocalRuntime, opMatchLocalRuntime, opConfirmOfflineModelIdle, opProbeLocalRuntimeVersion:
		err = o.executeModel(ctx, op, &d, &e, progress)
	case opStatus:
		if err = d.End(); err != nil {
			return
		}
		putStatus(&e, o.Status())
	case opGPUView:
		if err = d.End(); err != nil {
			return
		}
		// Same sampler as Core and local placement: one cooldown and failure latch.
		q, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		putGPUView(&e, gpuView(o.idleGPU.Sample(q)))
	case opStart:
		raw := d.Bytes(65536)
		if err = d.End(); err != nil {
			return
		}
		err = o.Start(raw)
		if err == nil {
			putStatus(&e, o.Status())
		}
	case opStop, opExit:
		if err = d.End(); err != nil {
			return
		}
		err = o.Stop(ctx)
		if err == nil {
			putStatus(&e, o.Status())
		}
		exit = op == opExit && o.current() == nil
	case opLoad:
		if err = d.End(); err != nil {
			return
		}
		var f Form
		f, err = o.form()
		putForm(&e, f)
	case opSave:
		r := getRuntime(&d)
		exists := d.Bool()
		raw := d.Bytes(65536)
		if err = d.End(); err != nil {
			return
		}
		if o.current() != nil {
			err = fmt.Errorf("stop API before changing configuration")
			return
		}
		if !exists {
			raw = nil
		}
		var checked config.Runtime
		checked, err = checkedRuntime(r)
		if err == nil {
			err = saveConfig(o.path, checked, raw)
		}
	case opInspect:
		prepare := d.Bool()
		r := getRuntime(&d)
		if err = d.End(); err != nil {
			return
		}
		c := o.current()
		var v *core.Core
		if c != nil {
			if prepare {
				err = fmt.Errorf("stop API before preparing configuration")
				return
			}
			v = c.Core
			o.mu.Lock()
			r.MSYS2Root = o.activeRoot
			o.mu.Unlock()
		} else {
			r, err = checkedRuntime(r)
			if err != nil {
				return
			}
			v = core.New(r)
		}
		q, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		report := v.Inspect(q)
		view := InspectionView{Report: report, Counts: [2]int{len(report.Unsloth.Models), len(report.Hermes.Models)}}
		if prepare {
			cfg, er := core.PrepareConfig(r.Config, report)
			if er == nil {
				view.Prepared = &cfg
			} else {
				view.PrepareIssue = er.Error()
			}
		}
		// The full catalogs stay in Core. GUI previously showed at most 80 rows.
		if len(view.Report.Unsloth.Models) > 80 {
			view.Report.Unsloth.Models = view.Report.Unsloth.Models[:80]
		}
		if len(view.Report.Hermes.Models) > 80 {
			view.Report.Hermes.Models = view.Report.Hermes.Models[:80]
		}
		view.InventoryIssue = "MSYS2 отключён; используйте Инструменты → AI DevKit."
		putInspectionView(&e, view)
	case opRun:
		id := d.String(128)
		if err = d.End(); err != nil {
			return
		}
		s := o.current()
		if s == nil {
			err = fmt.Errorf("API stopped")
			return
		}
		q, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		var vErr error
		v, vErr := s.Core.InspectRun(q, id)
		err = vErr
		putRunState(&e, v)
	case opRecover:
		if err = d.End(); err != nil {
			return
		}
		s := o.current()
		if s == nil {
			err = fmt.Errorf("API stopped")
			return
		}
		err = s.Core.Recover()
	case opProjects:
		cmd := getCommand(&d)
		if err = d.End(); err != nil {
			return
		}
		s := o.current()
		if s != nil {
			v, er := s.Core.Projects(cmd)
			err = er
			putProjectResult(&e, v)
		} else {
			v, er := service.OfflineProjects(o.path, cmd)
			err = er
			putProjectResult(&e, v)
		}
	case opGrant:
		writable := d.Bool()
		if err = d.End(); err != nil {
			return
		}
		s := o.current()
		if s == nil {
			err = fmt.Errorf("API stopped")
			return
		}
		_, token, er := s.Core.IssueWorkspaceGrant(writable)
		err = er
		e.PutString(token)
	case opRevoke:
		if err = d.End(); err != nil {
			return
		}
		s := o.current()
		if s == nil {
			err = fmt.Errorf("API stopped")
			return
		}
		s.Core.RevokeWorkspaceGrant()
	case opDiscover:
		if err = d.End(); err != nil {
			return
		}
		putReport(&e, components.Discover())
	case opLaunch:
		app := components.App(d.String(32))
		target, base := d.String(32768), d.String(2048)
		if err = d.End(); err != nil {
			return
		}
		q, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		msg, er := service.OpenComponent(q, app, target, base)
		err = er
		e.PutString(msg)
	case opSmoke:
		err = fmt.Errorf("MSYS2 disabled; use AI DevKit")
		return
	case opDevKit:
		if err = d.End(); err != nil {
			return
		}
		var r devkit.Report
		r, err = devkit.Query(ctx)
		if err == nil {
			devkit.Put(&e, r)
		}
	case opDevKitLocation:
		path := d.String(devkit.LocationLimit)
		if err = d.End(); err != nil {
			return
		}
		if path != "" {
			if err = devkit.SetLocation(path); err != nil {
				return
			}
		}
		root, issue := devkit.Location()
		e.PutString(root)
		if issue != nil {
			e.PutString(issue.Error())
		} else {
			e.PutString("")
		}
	case opDevKitCheck:
		if err = d.End(); err != nil {
			return
		}
		var r devkit.CheckReport
		r, err = devkit.CheckInstalled(ctx, func(done, total int, id string) {
			interval := (total + 15) / 16
			if progress != nil && (done == total || (done-1)%interval == 0) {
				progress(done, total, id)
			}
		})
		if err == nil {
			putDevKitCheck(&e, r)
		}
	case opDevKitConnection:
		path := d.String(devkit.LocationLimit)
		if err = d.End(); err != nil {
			return
		}
		connection, connectErr := devkit.Connect(ctx, path)
		if connectErr != nil {
			err = connectErr
			return
		}
		b, marshalErr := json.Marshal(connection)
		if marshalErr != nil || len(b) > devkit.ConnectionLimit {
			err = fmt.Errorf("DevKit connection report exceeds its limit")
			return
		}
		e.PutBytes(b)
	default:
		err = fmt.Errorf("unknown GUI operation")
		return
	}
	if err == nil {
		out, err = e.Bytes()
	}
	return
}
