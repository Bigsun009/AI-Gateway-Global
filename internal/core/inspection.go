package core

import (
	"aigateway/internal/adapter"
	"aigateway/internal/config"
	"context"
	"fmt"
	"slices"
	"sync"
	"time"
)

type Catalog struct {
	Available bool     `json:"available"`
	Issue     string   `json:"issue,omitempty"`
	Models    []string `json:"models"`
	Missing   []string `json:"missing"`
}
type Inspection struct {
	Unsloth            Catalog              `json:"unsloth"`
	Hermes             Catalog              `json:"hermes"`
	HermesCapabilities adapter.Capabilities `json:"hermes_capabilities"`
	CatalogsReady      bool                 `json:"catalogs_ready"`
	Transport          TransportHealth      `json:"transport"`
	Handshake          Handshake            `json:"handshake"`
}

// Handshake is a passive authenticated capability negotiation snapshot.
// A catalog proves reachability/authorization, not actual inference readiness.
type Handshake struct {
	Version         int       `json:"version"`
	ObservedAt      time.Time `json:"observed_at"`
	Unsloth         string    `json:"unsloth"`
	Hermes          string    `json:"hermes"`
	HermesChat      string    `json:"hermes_chat"`
	ExecutionTested bool      `json:"execution_tested"`
}

func handshake(v Inspection, now time.Time) Handshake {
	state := func(c Catalog) string {
		if c.Issue == "disabled" {
			return "disabled"
		}
		if !c.Available {
			return "catalog_unavailable"
		}
		if len(c.Missing) > 0 {
			return "configured_model_missing"
		}
		return "catalog_verified"
	}
	chat := "unknown"
	if v.HermesCapabilities.State == "available" {
		if value, ok := v.HermesCapabilities.Features["chat_completions"]; ok {
			if value {
				chat = "advertised"
			} else {
				chat = "unsupported"
			}
		}
	}
	return Handshake{Version: 1, ObservedAt: now.UTC(), Unsloth: state(v.Unsloth), Hermes: state(v.Hermes), HermesChat: chat}
}

func catalog(ids []string, err error, required []string) Catalog {
	v := Catalog{Available: err == nil, Models: []string{}, Missing: []string{}}
	if err == nil {
		v.Models = ids
		slices.Sort(v.Models)
	} else {
		v.Issue = err.Error()
	}
	for _, id := range required {
		if !slices.Contains(ids, id) {
			v.Missing = append(v.Missing, id)
		}
	}
	return v
}

// Passive observation only. Optional endpoints never trigger generation or writes.
func (c *Core) Inspect(ctx context.Context) Inspection {
	var v Inspection
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		if c.inference == nil {
			v.Unsloth = Catalog{Issue: "disabled", Models: []string{}, Missing: []string{}}
			return
		}
		ids, err := c.inference.Models(ctx)
		v.Unsloth = catalog(ids, err, c.cfg.InferenceModels)
	}()
	go func() {
		defer wg.Done()
		if c.agent == nil {
			v.Hermes = Catalog{Issue: "disabled", Models: []string{}, Missing: []string{}}
			return
		}
		ids, err := c.agent.Models(ctx)
		v.Hermes = catalog(ids, err, []string{c.cfg.Hermes.Model})
	}()
	go func() {
		defer wg.Done()
		if c.agent == nil {
			v.HermesCapabilities = adapter.Capabilities{State: "disabled"}
			return
		}
		v.HermesCapabilities = c.agent.HermesCapabilities(ctx)
	}()
	wg.Wait()
	v.Transport = c.TransportHealth()
	v.Handshake = handshake(v, time.Now())
	v.CatalogsReady = (c.inference == nil || v.Unsloth.Available && len(v.Unsloth.Missing) == 0) && (c.agent == nil || v.Hermes.Available && len(v.Hermes.Missing) == 0) && (c.inference != nil || c.agent != nil)
	c.recordProviders(v)
	return v
}
func (c *Core) InspectRun(ctx context.Context, id string) (adapter.RunState, error) {
	if c.agent == nil {
		return adapter.RunState{}, ErrModel
	}
	return c.agent.HermesRun(ctx, id)
}

// PrepareConfig only fills explicit template markers. Existing pinned choices
// are never replaced. A single advertised candidate is necessary for auto-fill.
func PrepareConfig(cfg config.Config, v Inspection) (config.Config, error) {
	if (cfg.ModelEnabled() && !v.Unsloth.Available) || (cfg.AgentEnabled() && !v.Hermes.Available) {
		return cfg, fmt.Errorf("enabled authenticated catalogs must be available")
	}
	choose := func(value, marker string, ids []string) (string, error) {
		if value == marker {
			if len(ids) != 1 || ids[0] == config.UnslothMarker || ids[0] == config.HermesMarker {
				return "", fmt.Errorf("automatic selection requires exactly one advertised ID; choose explicitly")
			}
			return ids[0], nil
		}
		if !slices.Contains(ids, value) {
			return "", fmt.Errorf("pinned model %q not advertised", value)
		}
		return value, nil
	}
	if cfg.ModelEnabled() {
		u, err := choose(cfg.Unsloth.Model, config.UnslothMarker, v.Unsloth.Models)
		if err != nil {
			return cfg, fmt.Errorf("model provider: %w", err)
		}
		models := slices.Clone(cfg.InferenceModels)
		for i, m := range models {
			if m == config.UnslothMarker {
				m = u
				models[i] = m
			}
			if !slices.Contains(v.Unsloth.Models, m) {
				return cfg, fmt.Errorf("inference model %q not advertised", m)
			}
		}
		cfg.Unsloth.Model = u
		cfg.InferenceModels = models
	}
	if cfg.AgentEnabled() {
		h, err := choose(cfg.Hermes.Model, config.HermesMarker, v.Hermes.Models)
		if err != nil {
			return cfg, fmt.Errorf("agent provider: %w", err)
		}
		cfg.Hermes.Model = h
	}
	return cfg, nil
}

// TransportHealth is a bounded, passive view, not a proof of model readiness.
type TransportHealth struct {
	Unsloth adapter.PathSnapshot `json:"unsloth"`
	Hermes  adapter.PathSnapshot `json:"hermes"`
}

func (c *Core) TransportHealth() TransportHealth {
	v := TransportHealth{Unsloth: adapter.PathSnapshot{State: "DISABLED"}, Hermes: adapter.PathSnapshot{State: "DISABLED"}}
	if c.inference != nil {
		v.Unsloth = c.inference.Health()
	}
	if c.agent != nil {
		v.Hermes = c.agent.Health()
	}
	return v
}
