package core

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/config"
	"context"
	"time"
)

// NewOfflineToolCore is only used under the exclusive checkpoint owner lock.
// It creates no inference clients and cannot admit an HTTP route. The caller
// owns the store lifetime and must not run a second Core against that store.
func NewOfflineToolCore(store *checkpoint.Store, dirty bool) *Core {
	return NewOfflineToolCoreWithPolicy(store, dirty, 0)
}
func NewOfflineToolCoreWithPolicy(store *checkpoint.Store, dirty bool, floor uint32) *Core {
	c := newCore(config.Runtime{Config: config.Config{Version: 2, HostRAMFloorMiB: floor}}, "toolchain_smoke")
	if store != nil {
		c.checkpoint = store
	}
	if dirty {
		c.state = State{Uncertain: true, Reason: "previous execution or first start not confirmed idle"}
	}
	return c
}

// RunToolTask admits one local diagnostic operation. The executor returns true
// only when it has evidence of a definite terminal outcome. The result is not
// released by the caller until durable settlement succeeds. Panics do not
// erase an ambiguous intent. No external API or scheduler bypass is exposed.
func (c *Core) RunToolTask(ctx context.Context, run func(context.Context) bool) error {
	return c.runLocalTask(ctx, "toolchain_smoke", 12*time.Minute, run)
}

// NewOfflineModelCore is valid only under the same exclusive owner lock.
func NewOfflineModelCore(store *checkpoint.Store, dirty bool, floor uint32) *Core {
	c := newCore(config.Runtime{Config: config.Config{Version: 2, HostRAMFloorMiB: floor}}, "model_inspect")
	if store != nil {
		c.checkpoint = store
	}
	if dirty {
		c.state = State{Uncertain: true, Reason: "previous execution or first start not confirmed idle"}
	}
	return c
}

func (c *Core) RunModelInspection(ctx context.Context, run func(context.Context) bool) error {
	return c.runLocalTask(ctx, "model_inspect", 2*time.Hour, run)
}

func (c *Core) runLocalTask(ctx context.Context, route string, timeout time.Duration, run func(context.Context) bool) error {
	if c.offlineRoute != route || c.checkpoint == nil || run == nil {
		return ErrModel
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	deadline, _ := ctx.Deadline()
	id, settle, err := c.admitOperation(false, false, deadline, taskProof{}, route)
	if err != nil {
		return err
	}
	reason := ""
	defer func() { _ = settle(reason) }()
	if e := c.checkHostRAM(); e != nil {
		if err := settle(""); err != nil {
			return err
		}
		return e
	}
	if !c.attachCancel(id, cancel) || ctx.Err() != nil || !c.markDispatch(id) {
		if err := settle(""); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return ErrBusy
	}
	reason = "local diagnostic outcome unknown; verify execution stopped before recovery"
	if run(ctx) {
		reason = ""
	}
	if err := settle(reason); err != nil {
		return err
	}
	if reason != "" {
		return ErrUncertain
	}
	return nil
}
