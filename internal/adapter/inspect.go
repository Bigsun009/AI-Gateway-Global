package adapter

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
)

// Probe states describe the HTTP contract, not execution readiness.
type Capabilities struct {
	State    string          `json:"state"`
	Features map[string]bool `json:"features,omitempty"`
}

func (c *Client) readObject(ctx context.Context, path string, out any) (string, error) {
	res, err := c.request(ctx, http.MethodGet, path, nil)
	if err != nil {
		return "unreachable", fmt.Errorf("local API request failed")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 404, 405, 501:
		return "unsupported", fmt.Errorf("HTTP %d", res.StatusCode)
	case 401, 403:
		return "unauthorized", fmt.Errorf("HTTP %d", res.StatusCode)
	case 200:
	default:
		return "failed", fmt.Errorf("HTTP %d", res.StatusCode)
	}
	mt, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		return "invalid", fmt.Errorf("unexpected content type")
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil || len(b) > 1<<20 || json.Unmarshal(b, out) != nil {
		return "invalid", fmt.Errorf("invalid or oversize response")
	}
	return "available", nil
}

func (c *Client) HermesCapabilities(ctx context.Context) Capabilities {
	var v struct {
		Object   string                     `json:"object"`
		Platform string                     `json:"platform"`
		Features map[string]json.RawMessage `json:"features"`
	}
	state, err := c.readObject(ctx, "/capabilities", &v)
	if err != nil {
		return Capabilities{State: state}
	}
	if v.Object != "hermes.api_server.capabilities" || v.Platform != "hermes-agent" || v.Features == nil || len(v.Features) > 256 {
		return Capabilities{State: "invalid"}
	}
	f := map[string]bool{}
	for _, k := range []string{"chat_completions", "responses_api", "run_submission", "run_status", "run_events_sse", "run_stop", "run_unknown_resolution", "reasoning_streaming", "tool_progress_events", "run_approval"} {
		if raw, ok := v.Features[k]; ok {
			switch string(raw) {
			case "true":
				f[k] = true
			case "false":
				f[k] = false
			default:
				return Capabilities{State: "invalid"}
			}
		}
	}
	return Capabilities{State: "available", Features: f}
}

type RunState struct {
	ID       string `json:"run_id"`
	Status   string `json:"status"`
	Terminal bool   `json:"terminal"`
}

// Only explicit, path-safe run identifiers can be queried; never infer global idle.
func (c *Client) HermesRun(ctx context.Context, id string) (RunState, error) {
	if len(id) < 5 || len(id) > 128 || !strings.HasPrefix(id, "run_") || strings.ContainsFunc(id, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-')
	}) {
		return RunState{}, fmt.Errorf("invalid run ID")
	}
	var v struct {
		Object string `json:"object"`
		ID     string `json:"run_id"`
		Status string `json:"status"`
	}
	_, err := c.readObject(ctx, "/runs/"+id, &v)
	if err != nil {
		return RunState{}, err
	}
	if v.Object != "hermes.run" || v.ID != id || v.Status == "" {
		return RunState{}, fmt.Errorf("invalid run status")
	}
	result := RunState{ID: id, Status: "unknown"}
	switch v.Status {
	case "completed", "failed", "cancelled", "interrupted":
		result.Status = v.Status
		result.Terminal = true
	case "started", "queued", "running", "stopping", "waiting_for_approval", "waiting_for_clarification", "unknown":
		result.Status = v.Status
	}
	return result, nil
}
