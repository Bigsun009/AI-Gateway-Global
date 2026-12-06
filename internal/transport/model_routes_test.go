package transport_test

import (
	"aigateway/internal/config"
	"aigateway/internal/core"
	"aigateway/internal/transport"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestModelRouteMetadata(t *testing.T) {
	a := fake(t, "real-llm", "u-key", echo)
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	c.Listen = "127.0.0.1:8765"
	h := transport.Handler(core.New(c), c)
	w := req(h, "/v1/gateway/model-routes", ui, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "configured_target_not_verified") || !strings.Contains(w.Body.String(), a.URL) || strings.Contains(w.Body.String(), "u-key") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := req(h, "/v1/gateway/model-routes", inf, ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	w = req(h, "/v1/chat/completions", ui, payload(config.ChatAlias))
	raw, err := base64.RawURLEncoding.DecodeString(w.Header().Get("X-Gateway-Route"))
	var route core.ModelRoute
	if w.Code != 200 || err != nil || json.Unmarshal(raw, &route) != nil || route.TargetModel != "real-llm" || route.Alias != config.ChatAlias || route.RuntimeState != "unknown" {
		t.Fatal(w.Code, string(raw), err)
	}
	if w := req(h, "/v1/chat/completions", ui, payload("invalid")); w.Code != 404 || w.Header().Get("X-Gateway-Route") != "" {
		t.Fatal(w.Code)
	}
	key := config.MetadataKey(ui)
	rpc := func(path, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://"+c.Listen+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("MCP-Protocol-Version", "2025-11-25")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	w = rpc("/mcp/metadata", key, list)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "model_routes") || strings.Contains(w.Body.String(), "write_result") {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, bad := range []string{ui, inf, "bad"} {
		if w = rpc("/mcp/metadata", bad, list); w.Code != 401 {
			t.Fatal(w.Code)
		}
	}
	if w = rpc("/mcp", key, list); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w = req(h, "/v1/models", key, ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	w = rpc("/mcp/metadata", key, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"model_routes","arguments":{}}}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "structuredContent") || !strings.Contains(w.Body.String(), "real-llm") {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, bad := range []string{`{"name":"write_result","arguments":{}}`, `{"name":"model_routes","arguments":{"project":"other"}}`, `{"name":"model_routes","arguments":null}`} {
		w = rpc("/mcp/metadata", key, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":`+bad+`}`)
		if !strings.Contains(w.Body.String(), `"code":-32602`) {
			t.Fatal(w.Body.String())
		}
	}
}

func TestPublicModelIDMigration(t *testing.T) {
	a := fake(t, "real-llm", "u-key", echo)
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	h := transport.Handler(core.New(c), c)
	w := req(h, "/v1/models", ui, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"AI Gateway"`) || strings.Contains(w.Body.String(), config.LegacyChatAlias) {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, id := range []string{"AI Gateway", "gateway-chat"} {
		w = req(h, "/v1/chat/completions", ui, payload(id))
		raw, err := base64.RawURLEncoding.DecodeString(w.Header().Get("X-Gateway-Route"))
		var route core.ModelRoute
		if w.Code != 200 || err != nil || json.Unmarshal(raw, &route) != nil || route.Alias != "AI Gateway" || route.TargetModel != "real-llm" || route.Role != "model" || route.CatalogState != "not_observed" || route.ExecutionQualification != "unverified" {
			t.Fatal(w.Code, w.Body.String(), string(raw), err)
		}
		w = req(h, "/inference/v1/chat/completions", inf, payload(id))
		if w.Code != 404 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
