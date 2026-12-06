package core

import (
	"aigateway/internal/adapter"
	"aigateway/internal/adapter/canonical"
	"aigateway/internal/config"
	"sync"
	"time"
)

// RouteCapability is the gateway-side protocol contract, not a claim about a
// model's native capabilities. Provider qualification must be a separate
// observation; a configured or discoverable model is not a tested model.
type RouteCapability struct {
	Enabled               bool     `json:"enabled"`
	Path                  string   `json:"path"`
	Models                []string `json:"models"`
	Protocol              string   `json:"protocol"`
	TextStreaming         bool     `json:"text_streaming"`
	FunctionCalls         string   `json:"function_calls"`
	FunctionStreaming     string   `json:"function_streaming"`
	SessionStorage        string   `json:"session_storage"`
	ProviderQualification string   `json:"provider_qualification"`
}
type CapabilitySnapshot struct {
	Version              int                  `json:"version"`
	Routes               []RouteCapability    `json:"routes"`
	MaxRequestBytes      int                  `json:"max_request_bytes"`
	MaxResponseBytes     int                  `json:"max_response_bytes"`
	MaxBridgeResultBytes int                  `json:"max_bridge_result_bytes"`
	Providers            []ProviderCapability `json:"providers"`
	AutomaticRouting     bool                 `json:"automatic_routing"`
}

// CapabilitySnapshot is passive and bounded. No probes, dispatch, or grants.
func (c *Core) Capabilities() CapabilitySnapshot {
	v := CapabilitySnapshot{Version: 2, MaxRequestBytes: canonical.MaxBody, MaxResponseBytes: adapter.MaxResponse, MaxBridgeResultBytes: canonical.MaxBody, Routes: []RouteCapability{
		{Path: "/callback/v1/chat/completions", Models: c.Models(true), Protocol: "ticket_bound_callback", TextStreaming: true, FunctionCalls: "provider_passthrough", FunctionStreaming: "provider_passthrough", SessionStorage: "ephemeral_ticket", ProviderQualification: "unverified"},
		{Path: "/inference/v1/chat/completions", Models: c.Models(true), Protocol: "standalone_or_legacy_callback_unverified", TextStreaming: true, FunctionCalls: "provider_passthrough", FunctionStreaming: "provider_passthrough", SessionStorage: "none", ProviderQualification: "unverified"},
		{Path: "/v1/chat/completions", Models: []string{config.ChatAlias}, Protocol: "canonical_chat", TextStreaming: true, FunctionCalls: "provider_passthrough", FunctionStreaming: "provider_passthrough", SessionStorage: "client_managed", ProviderQualification: "unverified"},
		{Path: "/v1/chat/completions", Models: []string{config.AgentAlias}, Protocol: "canonical_agent_chat", TextStreaming: true, FunctionCalls: "not_supported_at_boundary", FunctionStreaming: "not_supported_at_boundary", SessionStorage: "external_agent_managed", ProviderQualification: "unverified"},
		{Path: "/v1/responses", Models: []string{config.ChatAlias}, Protocol: "responses_stateless_bridge", TextStreaming: true, FunctionCalls: "validated_declared_functions", FunctionStreaming: "buffered_until_terminal_validation", SessionStorage: "explicit_store_false", ProviderQualification: "unverified"},
	}}
	for i := range v.Routes {
		r := &v.Routes[i]
		switch r.Protocol {
		case "ticket_bound_callback":
			r.Enabled = c.inference != nil && c.agent != nil
		case "canonical_agent_chat":
			r.Enabled = c.agent != nil
		default:
			r.Enabled = c.inference != nil
		}
		if !r.Enabled {
			r.Models = []string{}
			r.TextStreaming = false
			r.FunctionCalls = "disabled"
			r.FunctionStreaming = "disabled"
			r.ProviderQualification = "disabled"
		}
	}
	v.Providers = c.providerSnapshot(time.Now())
	return v
}

// Stable role identities; immutable snapshots, at most two observations. Catalog
// discovery is not execution qualification. No stored endpoint, token or prompt.
type ProviderID string

const ModelProviderID ProviderID = "model-local"
const AgentProviderID ProviderID = "agent-local"
const observationTTL = 60 * time.Second

type ProviderCapability struct {
	ID                     ProviderID `json:"id"`
	Role                   string     `json:"role"`
	Enabled                bool       `json:"enabled"`
	Contract               string     `json:"contract"`
	CatalogState           string     `json:"catalog_state"`
	ObservedAt             time.Time  `json:"observed_at,omitempty"`
	DeclaredChat           string     `json:"declared_chat"`
	ExecutionQualification string     `json:"execution_qualification"`
}
type providerObservations struct {
	mu           sync.Mutex
	model, agent ProviderCapability
}

func (c *Core) recordProviders(v Inspection) {
	c.providerObs.mu.Lock()
	defer c.providerObs.mu.Unlock()
	if v.Handshake.ObservedAt.Before(c.providerObs.model.ObservedAt) {
		return
	}
	c.providerObs.model = ProviderCapability{ID: ModelProviderID, Role: "model", Enabled: c.inference != nil, Contract: "openai_chat", CatalogState: v.Handshake.Unsloth, ObservedAt: v.Handshake.ObservedAt, DeclaredChat: "unknown", ExecutionQualification: "unverified"}
	c.providerObs.agent = ProviderCapability{ID: AgentProviderID, Role: "agent", Enabled: c.agent != nil, Contract: "agent_chat_hermes_compatibility", CatalogState: v.Handshake.Hermes, ObservedAt: v.Handshake.ObservedAt, DeclaredChat: v.Handshake.HermesChat, ExecutionQualification: "unverified"}
}
func (c *Core) providerSnapshot(now time.Time) []ProviderCapability {
	c.providerObs.mu.Lock()
	defer c.providerObs.mu.Unlock()
	v := []ProviderCapability{c.providerObs.model, c.providerObs.agent}
	for i := range v {
		p := &v[i]
		if i == 0 {
			p.ID = ModelProviderID
			p.Role = "model"
			p.Enabled = c.inference != nil
			p.Contract = "openai_chat"
		} else {
			p.ID = AgentProviderID
			p.Role = "agent"
			p.Enabled = c.agent != nil
			p.Contract = "agent_chat_hermes_compatibility"
		}
		p.ExecutionQualification = "unverified"
		if !p.Enabled {
			p.CatalogState = "disabled"
			p.DeclaredChat = "disabled"
			p.ExecutionQualification = "disabled"
		} else if p.ObservedAt.IsZero() {
			p.CatalogState = "not_observed"
			p.DeclaredChat = "unknown"
		} else if now.Sub(p.ObservedAt) > observationTTL {
			p.CatalogState = "stale"
			p.DeclaredChat = "unknown"
		}
	}
	return v
}
