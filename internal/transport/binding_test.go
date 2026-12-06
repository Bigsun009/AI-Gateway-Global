package transport_test

import (
	"aigateway/internal/core"
	"aigateway/internal/transport"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func requestHeaders(h http.Handler, path, key, body string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+key)
	r.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func TestExplicitCallbackHTTP(t *testing.T) {
	var calls atomic.Int32
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		calls.Add(1)
		if r.Header.Get("X-Gateway-Callback-Token") != "" {
			t.Error("credential forwarded")
		}
		echo(w, r, b)
	})
	defer a.Close()
	var h http.Handler
	var ticket core.AgentTicket
	b := fake(t, "real-agent", "h-key", func(w http.ResponseWriter, r *http.Request, body map[string]json.RawMessage) {
		if r.Header.Get("X-Gateway-Agent-Ticket") != "" {
			t.Error("start credential forwarded")
		}
		path := "/callback/v1/chat/completions"
		for _, x := range []struct {
			path, key, token, seq string
			want                  int
		}{{path, ui, ticket.CallbackToken, "1", 401}, {path, inf, "bad", "1", 403}, {path, inf, ticket.CallbackToken, "2", 403}, {"/inference/v1/chat/completions", inf, "", "", 403}, {path, inf, ticket.CallbackToken, "1", 200}, {path, inf, ticket.CallbackToken, "1", 403}, {path, inf, ticket.CallbackToken, "2", 200}} {
			headers := map[string]string{}
			if x.token != "" {
				headers["X-Gateway-Callback-Token"] = x.token
				headers["X-Gateway-Callback-Sequence"] = x.seq
			}
			res := requestHeaders(h, x.path, x.key, payload("real-llm"), headers)
			if res.Code != x.want {
				t.Errorf("%s want %d got %d: %s", x.path, x.want, res.Code, res.Body.String())
			}
		}
		echo(w, r, body)
	})
	defer b.Close()
	conf := cfg(a, b)
	co := core.New(conf)
	h = transport.Handler(co, conf)
	for _, key := range []string{inf, "bad"} {
		if res := requestHeaders(h, "/v1/gateway/agent-ticket", key, "", nil); res.Code != 401 {
			t.Fatal(res.Code)
		}
	}
	res := requestHeaders(h, "/v1/gateway/agent-ticket", ui, "", nil)
	if res.Code != 201 || json.Unmarshal(res.Body.Bytes(), &ticket) != nil || len(ticket.StartToken) != 64 || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(res.Code)
	}
	if r := requestHeaders(h, "/v1/chat/completions", ui, payload("gateway-hermes"), nil); r.Code != 403 {
		t.Fatal(r.Code)
	}
	headers := map[string]string{"X-Gateway-Agent-Ticket": ticket.StartToken}
	if r := requestHeaders(h, "/v1/chat/completions", ui, payload("AI Gateway"), headers); r.Code != 403 {
		t.Fatal(r.Code)
	}
	if r := requestHeaders(h, "/v1/chat/completions", ui, payload("gateway-hermes"), headers); r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
	if r := requestHeaders(h, "/v1/chat/completions", ui, payload("gateway-hermes"), headers); r.Code != 403 {
		t.Fatal(r.Code)
	}
	raw := req(h, "/v1/gateway/tasks", ui, "").Body.String()
	if strings.Contains(raw, ticket.StartToken) || strings.Contains(raw, ticket.CallbackToken) || !strings.Contains(raw, "ticket_bound_callback") {
		t.Fatal("diagnostic disclosure or missing binding")
	}
}
