package transport_test

import (
	"aigateway/internal/config"
	"aigateway/internal/core"
	"aigateway/internal/transport"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const ui = "ui-secret-1234567890123456789"
const inf = "inference-secret-1234567890123"

func jsonResponse(w http.ResponseWriter, s string) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, s)
}
func fake(t *testing.T, model, key string, fn func(http.ResponseWriter, *http.Request, map[string]json.RawMessage)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("wrong upstream credentials")
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			jsonResponse(w, fmt.Sprintf(`{"data":[{"id":%q}]}`, model))
		case "/v1/chat/completions":
			var b map[string]json.RawMessage
			if json.NewDecoder(r.Body).Decode(&b) != nil {
				w.WriteHeader(400)
				return
			}
			fn(w, r, b)
		default:
			w.WriteHeader(404)
		}
	}))
}
func cfg(a, b *httptest.Server) config.Runtime {
	return config.Runtime{Config: config.Config{TimeoutSeconds: 5, Unsloth: config.Endpoint{BaseURL: a.URL + "/v1", Model: "real-llm"}, Hermes: config.Endpoint{BaseURL: b.URL + "/v1", Model: "real-agent"}, InferenceModels: []string{"real-llm", "second-llm"}}, UIKey: ui, InferenceKey: inf, UnslothKey: "u-key", HermesKey: "h-key"}
}
func req(h http.Handler, path, key, body string) *httptest.ResponseRecorder {
	method := "POST"
	if body == "" {
		method = "GET"
	}
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+key)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func payload(m string) string {
	return fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"проверка"}]}`, m)
}
func echo(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
	jsonResponse(w, fmt.Sprintf(`{"model":%s,"choices":[{"message":{"content":"OK"},"finish_reason":"stop"}]}`, b["model"]))
}
func TestRoutesAndAuth(t *testing.T) {
	a := fake(t, "real-llm", "u-key", echo)
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	h := transport.Handler(core.New(c), c)
	for _, x := range []struct {
		path, key, model, want string
		status                 int
	}{{"/v1/chat/completions", ui, "AI Gateway", "real-llm", 200}, {"/v1/chat/completions", ui, "gateway-hermes", "real-agent", 200}, {"/inference/v1/chat/completions", inf, "second-llm", "second-llm", 200}, {"/v1/chat/completions", inf, "AI Gateway", "unauthorized", 401}, {"/inference/v1/chat/completions", ui, "real-llm", "unauthorized", 401}, {"/inference/v1/chat/completions", inf, "gateway-hermes", "not allowed", 404}, {"/v1/chat/completions", ui, "unknown", "not allowed", 404}} {
		w := req(h, x.path, x.key, payload(x.model))
		if w.Code != x.status || !strings.Contains(w.Body.String(), x.want) {
			t.Errorf("%s %s: %d %s", x.path, x.model, w.Code, w.Body.String())
		}
	}
	if w := req(h, "/v1/models", ui, ""); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	} else {
		var catalog struct {
			Data []struct {
				ID          string `json:"id"`
				DisplayName string `json:"display_name"`
			} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &catalog); err != nil || len(catalog.Data) != 2 || catalog.Data[0].ID != "AI Gateway" || catalog.Data[1].ID != "gateway-hermes" || !strings.Contains(catalog.Data[0].DisplayName, "real-llm") {
			t.Fatal(w.Body.String(), err)
		}
	}
	if w := req(h, "/inference/v1/models", inf, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "second-llm") {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestHermesCallbackNoDeadlock(t *testing.T) {
	a := fake(t, "real-llm", "u-key", echo)
	defer a.Close()
	var gateway *httptest.Server
	b := fake(t, "real-agent", "h-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		q, e := http.NewRequestWithContext(r.Context(), "POST", gateway.URL+"/inference/v1/chat/completions", strings.NewReader(payload("real-llm")))
		if e != nil {
			t.Error(e)
			return
		}
		q.Header.Set("Authorization", "Bearer "+inf)
		q.Header.Set("Content-Type", "application/json")
		res, e := http.DefaultClient.Do(q)
		if e != nil {
			t.Error(e)
			w.WriteHeader(502)
			return
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			t.Error(res.StatusCode)
			w.WriteHeader(502)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.Copy(w, res.Body)
	})
	defer b.Close()
	c := cfg(a, b)
	gateway = httptest.NewServer(transport.Handler(core.New(c), c))
	defer gateway.Close()
	q, _ := http.NewRequest("POST", gateway.URL+"/v1/chat/completions", strings.NewReader(payload("gateway-hermes")))
	q.Header.Set("Authorization", "Bearer "+ui)
	q.Header.Set("Content-Type", "application/json")
	res, e := (&http.Client{Timeout: 3 * time.Second}).Do(q)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || !strings.Contains(string(body), "real-llm") {
		t.Fatal(res.StatusCode, string(body))
	}
}
func TestBusyAndRelease(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		if calls.Add(1) == 1 {
			close(started)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		echo(w, r, b)
	})
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	h := transport.Handler(core.New(c), c)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- req(h, "/v1/chat/completions", ui, payload("AI Gateway")) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("not started")
	}
	if w := req(h, "/v1/gateway/recover", ui, `{"confirmed_external_idle":true}`); w.Code != 409 {
		t.Fatal(w.Code)
	}
	if w := req(h, "/inference/v1/chat/completions", inf, payload("real-llm")); w.Code != 429 {
		t.Error(w.Code)
	}
	if w := req(h, "/v1/chat/completions", ui, payload("gateway-hermes")); w.Code != 429 {
		t.Error(w.Code)
	}
	close(release)
	if w := <-done; w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w := req(h, "/v1/chat/completions", ui, payload("AI Gateway")); w.Code != 200 {
		t.Fatal(w.Code)
	}
}
func TestStreamAndToolCalling(t *testing.T) {
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		if string(b["stream"]) == "true" {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"OK\"}}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		if len(b["tools"]) == 0 {
			t.Error("tools lost")
		}
		jsonResponse(w, `{"choices":[{"message":{"tool_calls":[{"id":"test","type":"function","function":{"name":"check","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`)
	})
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	h := transport.Handler(core.New(c), c)
	w := req(h, "/v1/chat/completions", ui, `{"model":"AI Gateway","messages":[{"role":"user","content":"test"}],"stream":true}`)
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/event-stream" || w.Header().Get("X-Gateway-Route") == "" || !strings.Contains(w.Body.String(), "[DONE]") {
		t.Fatal(w.Code, w.Body.String())
	}
	w = req(h, "/inference/v1/chat/completions", inf, `{"model":"real-llm","messages":[{"role":"user","content":"test"}],"tools":[{"type":"function","function":{"name":"check"}}]}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "tool_calls") {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestRejectInvalidAndOversize(t *testing.T) {
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		t.Error("invalid request reached upstream")
	})
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	h := transport.Handler(core.New(c), c)
	for _, body := range []string{`{`, `{"model":"AI Gateway","messages":[]}`, `{"model":"gateway-hermes","messages":[{"role":"user","content":"x"}],"provider":"cloud"}`, `{"model":"AI Gateway","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://example.com/a"}}]}]}`} {
		if w := req(h, "/v1/chat/completions", ui, body); w.Code != 400 {
			t.Errorf("%d %s", w.Code, w.Body.String())
		}
	}
	if w := req(h, "/v1/chat/completions", ui, strings.Repeat("x", transport.MaxRequest+1)); w.Code != 413 {
		t.Fatal(w.Code)
	}
}
func TestFailureNoRetryAndRedirect(t *testing.T) {
	var calls atomic.Int32
	var redirected atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected.Store(true) }))
	defer other.Close()
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		calls.Add(1)
		http.Redirect(w, r, other.URL, 307)
	})
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	h := transport.Handler(core.New(c), c)
	w := req(h, "/v1/chat/completions", ui, payload("AI Gateway"))
	if w.Code != 502 || calls.Load() != 1 || redirected.Load() {
		t.Fatal(w.Code, calls.Load(), redirected.Load())
	}
}
func TestCancelReleasesSlot(t *testing.T) {
	started := make(chan struct{})
	var calls atomic.Int32
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		if calls.Add(1) == 1 {
			close(started)
			<-r.Context().Done()
			return
		}
		echo(w, r, b)
	})
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	co := core.New(c)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		reply, e := co.Execute(ctx, false, []byte(payload("AI Gateway")))
		if reply != nil {
			reply.Close()
		}
		done <- e
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("not started")
	}
	cancel()
	select {
	case e := <-done:
		if e == nil {
			t.Fatal("expected cancellation")
		}
	case <-time.After(time.Second):
		t.Fatal("did not cancel")
	}
	h := transport.Handler(co, c)
	if w := req(h, "/v1/chat/completions", ui, payload("AI Gateway")); w.Code != 409 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := req(h, "/v1/gateway/recover", ui, `{"confirmed_external_idle":true}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := req(h, "/v1/chat/completions", ui, payload("AI Gateway")); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestUncertainRecoveryAndAuth(t *testing.T) {
	var calls atomic.Int32
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		if calls.Add(1) == 1 {
			jsonResponse(w, `{"error":{"message":"secret upstream detail"}}`)
			return
		}
		echo(w, r, b)
	})
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	h := transport.Handler(core.New(c), c)
	if w := req(h, "/v1/chat/completions", ui, payload("AI Gateway")); w.Code != 502 || strings.Contains(w.Body.String(), "secret upstream") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := req(h, "/v1/gateway/status", ui, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"uncertain":true`) {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := req(h, "/v1/chat/completions", ui, payload("gateway-hermes")); w.Code != 409 {
		t.Fatal(w.Code)
	}
	for _, x := range []struct {
		k, b string
		n    int
	}{{inf, `{"confirmed_external_idle":true}`, 401}, {ui, `{"confirmed_external_idle":false}`, 400}, {ui, `{"confirmed_external_idle":true} {}`, 400}, {ui, `{"confirmed_external_idle":true}`, 200}} {
		if w := req(h, "/v1/gateway/recover", x.k, x.b); w.Code != x.n {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if w := req(h, "/v1/chat/completions", ui, payload("AI Gateway")); w.Code != 200 || calls.Load() != 2 {
		t.Fatal(w.Code, calls.Load())
	}
}
func TestTruncatedSSEHTTP(t *testing.T) {
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\n")
	})
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	co := core.New(c)
	s := httptest.NewServer(transport.Handler(co, c))
	defer s.Close()
	r, _ := http.NewRequest("POST", s.URL+"/v1/chat/completions", strings.NewReader(`{"model":"AI Gateway","messages":[{"role":"user","content":"x"}],"stream":true}`))
	r.Header.Set("Authorization", "Bearer "+ui)
	r.Header.Set("Content-Type", "application/json")
	res, e := s.Client().Do(r)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	raw, e := io.ReadAll(res.Body)
	if e == nil || strings.Contains(string(raw), "[DONE]") {
		t.Fatal("expected interrupted stream", e, string(raw))
	}
	if !co.Status().Uncertain {
		t.Fatal("missing uncertain state")
	}
}
func TestResponseModeMismatch(t *testing.T) {
	a := fake(t, "real-llm", "u-key", echo)
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	co := core.New(c)
	h := transport.Handler(co, c)
	if w := req(h, "/v1/chat/completions", ui, `{"model":"AI Gateway","messages":[{"role":"user","content":"x"}],"stream":true}`); w.Code != 502 || !co.Status().Uncertain {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestRejectionVersusAmbiguousFailure(t *testing.T) {
	for _, x := range []struct {
		status    int
		uncertain bool
	}{{400, false}, {401, false}, {429, false}, {500, true}, {503, true}} {
		t.Run(fmt.Sprint(x.status), func(t *testing.T) {
			var calls atomic.Int32
			a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
				calls.Add(1)
				w.WriteHeader(x.status)
			})
			defer a.Close()
			b := fake(t, "real-agent", "h-key", echo)
			defer b.Close()
			c := cfg(a, b)
			co := core.New(c)
			h := transport.Handler(co, c)
			w := req(h, "/v1/chat/completions", ui, payload("AI Gateway"))
			if w.Code != 502 && w.Code != 429 {
				t.Fatal(w.Code)
			}
			if co.Status().Uncertain != x.uncertain || calls.Load() != 1 {
				t.Fatal(co.Status(), calls.Load())
			}
		})
	}
}

// Refusal before acquiring an upstream socket must not poison future work.
func TestNoDispatchDoesNotQuarantine(t *testing.T) {
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	// A closed ephemeral listener can be reused by an unrelated test, even
	// the agent below. Port zero cannot be assigned to a listening endpoint.
	// This deliberately non-production Runtime fixture tests dial failure;
	// the production config validator still rejects port zero.
	runtime := cfg(b, b)
	runtime.Unsloth.BaseURL = "http://127.0.0.1:0/v1"
	c := core.New(runtime)
	h := transport.Handler(c, runtime)
	if w := req(h, "/v1/chat/completions", ui, payload("AI Gateway")); w.Code != 503 {
		t.Fatal(w.Code, w.Body.String())
	}
	if st := c.Status(); st.Uncertain || st.UIActive || st.InferenceActive {
		t.Fatal(st)
	}
	if w := req(h, "/v1/chat/completions", ui, payload("gateway-hermes")); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
}

// Saturating the slow probe class cannot consume the reserved fast CONTROL
// handler slots or the independent upstream DATA pool.
func TestSlowProbesDoNotStarveChatOrStatus(t *testing.T) {
	started := make(chan struct{}, 2)
	unblock := make(chan struct{})
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			started <- struct{}{}
			select {
			case <-unblock:
			case <-r.Context().Done():
				return
			}
			jsonResponse(w, `{"data":[{"id":"real-llm"}]}`)
		case "/v1/chat/completions":
			jsonResponse(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	runtime := cfg(a, b)
	c := core.New(runtime)
	h := transport.Handler(c, runtime)
	done := make(chan struct{}, 2)
	defer func() {
		close(unblock)
		for i := 0; i < 2; i++ {
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Error("probe did not drain")
			}
		}
	}()
	for i := 0; i < 2; i++ {
		go func() { req(h, "/v1/gateway/inspect", ui, ""); done <- struct{}{} }()
	}
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("probe did not start")
		}
	}
	if w := req(h, "/v1/gateway/inspect", ui, ""); w.Code != 429 || w.Header().Get("Retry-After") != "1" {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := req(h, "/v1/gateway/status", ui, ""); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w := req(h, "/v1/chat/completions", ui, payload("AI Gateway")); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if v := c.TransportHealth().Unsloth; v.ValidatedCompletions != 1 {
		t.Fatal(v)
	}
}

func TestHeaderHealthDoesNotHideInvalidCompletion(t *testing.T) {
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		jsonResponse(w, `{"error":"truncated"}`)
	})
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	runtime := cfg(a, b)
	c := core.New(runtime)
	h := transport.Handler(c, runtime)
	if w := req(h, "/v1/chat/completions", ui, payload("AI Gateway")); w.Code != 502 {
		t.Fatal(w.Code)
	}
	if v := c.TransportHealth().Unsloth; v.LastHTTPStatus != 200 || v.AmbiguousCompletions != 1 || v.ValidatedCompletions != 0 || !c.Status().Uncertain {
		t.Fatal(v, c.Status())
	}
}
