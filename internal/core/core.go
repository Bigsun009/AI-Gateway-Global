package core

import (
	"aigateway/internal/adapter"
	"aigateway/internal/adapter/canonical"
	"aigateway/internal/config"
	"aigateway/internal/core/subengine/resource"
	"aigateway/internal/core/subengine/telemetry"
	"aigateway/internal/core/subengine/telemetry/gpu"
	"aigateway/internal/workspace"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"
)

var ErrBusy = errors.New("active request; wait for its completion")
var ErrModel = errors.New("model not allowed on this route")
var ErrUncertain = errors.New("upstream execution state unknown; verify external task before recovery")
var ErrStorage = errors.New("checkpoint write failed; verify storage and external task before recovery")
var ErrCapability = errors.New("provider explicitly reports unsupported capability")
var ErrInput = errors.New("unsupported or invalid request field")

type Core struct {
	offlineRoute   string // local diagnostics only: no HTTP providers
	cfg            config.Runtime
	inference      adapter.ModelProvider
	agent          adapter.AgentProvider
	mu             sync.Mutex
	transitionMu   sync.Mutex // serializes admission/recovery/settlement without holding mu during I/O
	transitioning  bool       // protected by mu; prevents project/grant changes during persistence
	state          State
	checkpoint     interface{ Save(bool) error }
	workspace      *workspace.Catalog
	workspaceErr   error
	projectEditing bool
	grants         grants
	analysis       requestAnalysisState
	tasks          taskSlots
	binding        *agentBinding
	providerObs    providerObservations
	resources      *resource.Manager
	queue          *resource.Queue
	telemetry      *telemetry.Sampler
	gpuTelemetry   *gpu.Sampler
	hostMemory     func() *telemetry.Memory
	hostGuard      hostRAMCheck
}

func New(c config.Runtime) *Core {
	return newCore(c, "")
}

func newCore(c config.Runtime, offlineRoute string) *Core {
	limits := resource.LegacyLimits()
	if offlineRoute == "toolchain_smoke" {
		limits[resource.Build] = resource.Limit{Known: true, Capacity: 1}
	}
	if !c.ModelEnabled() {
		limits[resource.Model] = resource.Limit{Known: true}
	}
	if !c.AgentEnabled() {
		limits[resource.Agent] = resource.Limit{Known: true}
	}
	if offlineRoute == "model_inspect" {
		limits[resource.Model] = resource.Limit{Known: true, Capacity: 1}
	}
	v := &Core{offlineRoute: offlineRoute, cfg: c, resources: resource.New(limits), queue: resource.NewQueue(), telemetry: telemetry.New(), gpuTelemetry: gpu.New(), hostMemory: telemetry.ReadHostMemory}
	if c.ModelEnabled() {
		v.inference = adapter.New(c.Unsloth.BaseURL, c.UnslothKey)
	}
	if c.AgentEnabled() {
		v.agent = adapter.New(c.Hermes.BaseURL, c.HermesKey)
	}
	return v
}

// NewPersistent is used by the server; New is only for passive probes and tests.
func NewPersistent(cfg config.Runtime, store interface{ Save(bool) error }, dirty bool) *Core {
	return NewPersistentWithObservation(cfg, store, dirty, nil, nil)
}

// The process owner can supply its existing passive samplers before the Core
// becomes visible to any request. Preserve the GPU failure latch and cooldown
// across API restart; never run two independent probe controllers.
func NewPersistentWithObservation(cfg config.Runtime, store interface{ Save(bool) error }, dirty bool, host *telemetry.Sampler, graphics *gpu.Sampler) *Core {
	c := New(cfg)
	if host != nil {
		c.telemetry = host
	}
	if graphics != nil {
		c.gpuTelemetry = graphics
	}
	c.checkpoint = store
	if dirty {
		c.state.Uncertain = true
		c.state.Reason = "previous execution or first start not confirmed idle"
	}
	return c
}
func (c *Core) Models(infer bool) []string {
	if infer {
		if c.inference == nil {
			return []string{}
		}
		return slices.Clone(c.cfg.InferenceModels)
	}
	models := []string{}
	if c.inference != nil {
		models = append(models, config.ChatAlias)
	}
	if c.agent != nil {
		models = append(models, config.AgentAlias)
	}
	return models
}

type Reply struct {
	Route         ModelRoute
	Response      *http.Response
	Stream        bool
	Agent         bool
	release       func(string) error
	once          sync.Once
	reason        string
	outcome       string
	endpoint      adapter.ExecutionProvider
	cancel        context.CancelFunc
	settlementErr error
}

// Complete only after a fully validated terminal response or definite rejection.
func (r *Reply) Complete() { r.reason = ""; r.outcome = "validated" }
func (r *Reply) Reject()   { r.reason = ""; r.outcome = "rejected" }

// Commit records the validated or rejected outcome before a final response is
// published. Close remains the conservative ambiguous fallback on all other exits.
func (r *Reply) Commit() error {
	if r.outcome != "validated" && r.outcome != "rejected" {
		return ErrUncertain
	}
	r.Close()
	return r.settlementErr
}
func (r *Reply) Close() {
	r.once.Do(func() {
		if r.cancel != nil {
			defer r.cancel()
		}
		r.Response.Body.Close()
		r.settlementErr = r.release(r.reason)
		if r.endpoint != nil {
			outcome := r.outcome
			if r.settlementErr != nil {
				outcome = "ambiguous"
			}
			r.endpoint.ObserveCompletion(outcome)
		}
	})
}

// A UI task and its callback inference use different slots to avoid a deadlock.
// Direct chat uses both slots. No implicit retries or model fallback.
func (c *Core) Execute(ctx context.Context, infer bool, body []byte) (*Reply, error) {
	r, err := canonical.DecodeChat(body)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrInput, canonical.ErrorCode(err))
	}
	return c.executeCanonical(ctx, infer, r)
}

// ExecuteBound is the explicit ticket-bound HTTP ingress. Empty proof is
// deliberately not accepted here; Execute remains the legacy route.
func (c *Core) ExecuteBound(ctx context.Context, infer bool, body []byte, start, callback string, sequence uint64) (*Reply, error) {
	if (start == "") == (callback == "") {
		return nil, ErrBinding
	}
	r, err := canonical.DecodeChat(body)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrInput, canonical.ErrorCode(err))
	}
	return c.executeWithProof(ctx, infer, r, taskProof{start, callback, sequence})
}

// All public ingress routes share one typed execution path. Encode only at
// the existing Chat provider boundary; the original alias remains in r.
func (c *Core) executeCanonical(ctx context.Context, infer bool, r canonical.Request) (*Reply, error) {
	return c.executeWithProof(ctx, infer, r, taskProof{})
}
func (c *Core) executeWithProof(ctx context.Context, infer bool, r canonical.Request, proof taskProof) (*Reply, error) {
	model := r.Model
	if !infer && config.IsChatAlias(model) {
		model = config.ChatAlias
	}
	stream := r.Stream
	isAgent := !infer && model == config.AgentAlias
	if isAgent && (r.ToolsPresent || len(r.Tools) > 0 || r.ChatOptions.AgentForbidden()) {
		return nil, ErrInput
	}
	var dest adapter.ExecutionProvider = c.inference
	target := model
	if infer {
		if !slices.Contains(c.cfg.InferenceModels, model) {
			return nil, ErrModel
		}
	} else {
		switch model {
		case config.ChatAlias:
			target = c.cfg.Unsloth.Model
		case config.AgentAlias:
			target = c.cfg.Hermes.Model
			dest = c.agent
		default:
			return nil, ErrModel
		}
	}
	if dest == nil {
		return nil, ErrModel
	}
	if isAgent && c.providerSnapshot(time.Now())[1].DeclaredChat == "unsupported" {
		return nil, ErrCapability
	}
	upstream := r
	upstream.Model = target
	b, err := canonical.EncodeChat(upstream)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrInput, canonical.ErrorCode(err))
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	deadline, _ := ctx.Deadline()
	taskID, release, err := c.admitScheduled(ctx, infer, isAgent, deadline, proof)
	if err != nil {
		return nil, err
	}
	owned := true
	ctx, localCancel := context.WithCancel(ctx)
	var childCancel context.CancelFunc
	cancel := func() {
		localCancel()
		if childCancel != nil {
			childCancel()
		}
	}
	handedOff := false
	defer func() {
		if !handedOff {
			cancel()
		}
	}()
	defer func() {
		if owned {
			release("internal request failure; execution state unknown")
		}
	}()
	if !c.attachCancel(taskID, localCancel) {
		owned = false
		release("")
		return nil, context.Canceled
	}
	if proof.callback != "" {
		ctx, childCancel, err = c.callbackContext(ctx, taskID)
		if err != nil {
			owned = false
			release("")
			return nil, err
		}
	}
	if !infer {
		last := r.Messages[len(r.Messages)-1]
		c.observeRequest(ctx, isAgent, string(last.Role), last.Text, taskID)
	}
	if err = ctx.Err(); err != nil {
		owned = false
		release("")
		return nil, err
	}
	if err = c.checkHostRAM(); err != nil {
		owned = false
		if e := release(""); e != nil {
			return nil, e
		}
		return nil, err
	}
	if !c.markDispatch(taskID) {
		owned = false
		release("")
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrBinding
	}
	res, err := dest.Chat(ctx, b)
	if err != nil {
		owned = false
		if errors.Is(err, adapter.ErrNotDispatched) {
			release("")
		} else {
			release("upstream request failed or cancelled")
		}
		return nil, err
	}
	owned = false
	handedOff = true
	return &Reply{Route: c.modelRoute(model, target, isAgent), cancel: cancel, Response: res, Stream: stream, Agent: isAgent, release: release, reason: "upstream response not confirmed complete", outcome: "ambiguous", endpoint: dest}, nil
}
