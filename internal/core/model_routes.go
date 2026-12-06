package core

import (
	"aigateway/internal/config"
	"time"
)

// ModelRoute describes the configured execution destination, not a proof of
// the loaded model or native runtime. Never infer either from a port or name.
// This snapshot contains no credentials, prompts, separately discovered file paths or task IDs.
// Configured model IDs themselves may contain path-like strings.
type ModelRoute struct {
	Alias                  string     `json:"alias"`
	Provider               ProviderID `json:"provider"`
	TargetModel            string     `json:"target_model"`
	Endpoint               string     `json:"endpoint"`
	Protocol               string     `json:"protocol"`
	RuntimeState           string     `json:"runtime_state"`
	ModelState             string     `json:"model_state"`
	Role                   string     `json:"role"`
	CatalogState           string     `json:"catalog_state"`
	CatalogObservedAt      string     `json:"catalog_observed_at,omitempty"`
	ExecutionQualification string     `json:"execution_qualification"`
}

func (c *Core) modelRoute(alias, target string, agent bool) ModelRoute {
	v := ModelRoute{Alias: alias, TargetModel: target, Provider: ModelProviderID, Endpoint: c.cfg.Unsloth.BaseURL, Protocol: "openai_chat", RuntimeState: "unknown", ModelState: "configured_target_not_verified"}
	if agent {
		v.Provider = AgentProviderID
		v.Endpoint = c.cfg.Hermes.BaseURL
		v.Protocol = "agent_chat"
		v.ModelState = "configured_agent_profile_not_verified"
	}
	providers := c.providerSnapshot(time.Now())
	p := providers[0]
	if agent {
		p = providers[1]
	}
	v.Role = p.Role
	v.CatalogState = p.CatalogState
	v.ExecutionQualification = p.ExecutionQualification
	if !p.ObservedAt.IsZero() {
		v.CatalogObservedAt = p.ObservedAt.UTC().Format(time.RFC3339Nano)
	}
	return v
}

// ModelRoutes is bounded, passive, and lists only enabled public aliases.
func (c *Core) ModelRoutes() []ModelRoute {
	v := []ModelRoute{}
	if c.inference != nil {
		v = append(v, c.modelRoute(config.ChatAlias, c.cfg.Unsloth.Model, false))
	}
	if c.agent != nil {
		v = append(v, c.modelRoute(config.AgentAlias, c.cfg.Hermes.Model, true))
	}
	return v
}
