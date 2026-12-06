package transport_test

import (
	"aigateway/internal/core"
	"aigateway/internal/transport"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSingleProviderRoutes(t *testing.T) {
	a := fake(t, "real-llm", "u-key", echo)
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	for _, model := range []bool{true, false} {
		c := cfg(a, b)
		c.Version = 2
		if model {
			c.Hermes.BaseURL = ""
		} else {
			c.Unsloth.BaseURL = ""
		}
		co := core.New(c)
		h := transport.Handler(co, c)
		for _, x := range []struct {
			m       string
			enabled bool
		}{{"AI Gateway", model}, {"gateway-hermes", !model}} {
			w := req(h, "/v1/chat/completions", ui, payload(x.m))
			want := 404
			if x.enabled {
				want = 200
			}
			if w.Code != want {
				t.Fatal(x, w.Code, w.Body.String())
			}
		}
		w := req(h, "/v1/models", ui, "")
		if strings.Contains(w.Body.String(), "AI Gateway") != model || strings.Contains(w.Body.String(), "gateway-hermes") == model {
			t.Fatal(w.Body.String())
		}
		v := co.Capabilities()
		if v.Providers[0].Enabled != model || v.Providers[1].Enabled == model || v.Routes[0].Enabled {
			t.Fatal(v)
		}
		w = req(h, "/v1/gateway/inspect", ui, "")
		var inspected core.Inspection
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &inspected) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		if model && inspected.Hermes.Issue != "disabled" || !model && inspected.Unsloth.Issue != "disabled" {
			t.Fatal(inspected)
		}
		if model {
			if _, e := co.IssueAgentTicket(""); !errors.Is(e, core.ErrModel) {
				t.Fatal(e)
			}
		}
	}
}

// Fail only at settlement: a valid upstream response is insufficient to
// publish success. No check of a later global state can substitute for commit.
type failSettlement struct{ writes int }

func (s *failSettlement) Save(dirty bool) error {
	s.writes++
	if !dirty {
		return fmt.Errorf("test disk failure")
	}
	return nil
}
func TestNoFinalJSONOnSettlementFailure(t *testing.T) {
	a := fake(t, "real-llm", "u-key", echo)
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	for _, v := range []struct{ path, body string }{{"/v1/chat/completions", payload("AI Gateway")}, {"/v1/responses", `{"model":"AI Gateway","store":false,"input":"x"}`}} {
		store := &failSettlement{}
		co := core.NewPersistent(c, store, false)
		w := req(transport.Handler(co, c), v.path, ui, v.body)
		if w.Code != 503 || store.writes != 2 || !co.Status().StorageFault || strings.Contains(w.Body.String(), `"choices"`) || strings.Contains(w.Body.String(), `"output"`) {
			t.Fatal(w.Code, w.Body.String(), store.writes, co.Status())
		}
	}
}
func TestNoTerminalStreamOnSettlementFailure(t *testing.T) {
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hello\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	})
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	for _, v := range []struct{ path, body, terminal string }{{"/v1/chat/completions", `{"model":"AI Gateway","messages":[{"role":"user","content":"x"}],"stream":true}`, "[DONE]"}, {"/v1/responses", `{"model":"AI Gateway","store":false,"input":"x","stream":true}`, "response.completed"}} {
		store := &failSettlement{}
		co := core.NewPersistent(c, store, false)
		// Recorder preserves bytes written before abort, even if handler panics.
		checkAbort(t, transport.Handler(co, c), v.path, v.body, v.terminal)
		if store.writes != 2 || !co.Status().StorageFault {
			t.Fatal(store.writes, co.Status())
		}
	}
}

func checkAbort(t *testing.T, h http.Handler, path, body, terminal string) {
	t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+ui)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	var got any
	func() { defer func() { got = recover() }(); h.ServeHTTP(w, r) }()
	if got != http.ErrAbortHandler || strings.Contains(w.Body.String(), terminal) {
		t.Fatal(got, w.Body.String())
	}
}

func TestNoFunctionPublicationBeforeSettlement(t *testing.T) {
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"inspect","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n")
	})
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	store := &failSettlement{}
	co := core.NewPersistent(c, store, false)
	w := req(transport.Handler(co, c), "/v1/responses", ui, `{"model":"AI Gateway","store":false,"input":"x","stream":true,"tools":[{"type":"function","name":"inspect","strict":false}]}`)
	if w.Code != 503 || store.writes != 2 || !co.Status().StorageFault || strings.Contains(w.Body.String(), "function_call_arguments") || strings.Contains(w.Body.String(), "call_a") {
		t.Fatal(w.Code, w.Body.String(), store.writes, co.Status())
	}
}
