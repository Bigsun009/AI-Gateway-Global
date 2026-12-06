package adapter

import (
	"context"
	"net/http"
)

// ModelProvider and AgentProvider share the existing HTTP adapter, but Core
// no longer depends on a concrete network client. Agent-specific observation
// is not required of a model provider. No contract authorizes retries.
type ExecutionProvider interface {
	Chat(context.Context, []byte) (*http.Response, error)
	Models(context.Context) ([]string, error)
	Health() PathSnapshot
	ObserveCompletion(string)
}
type ModelProvider interface{ ExecutionProvider }
type AgentProvider interface {
	ExecutionProvider
	HermesCapabilities(context.Context) Capabilities
	HermesRun(context.Context, string) (RunState, error)
}

var _ ModelProvider = (*Client)(nil)
var _ AgentProvider = (*Client)(nil)
