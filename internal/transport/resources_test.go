package transport_test

import (
	"aigateway/internal/core"
	"aigateway/internal/transport"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCancelInFlightAndResourceDiagnostics(t *testing.T) {
	entered := make(chan struct{})
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		close(entered)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	})
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	conf := cfg(a, b)
	c := core.New(conf)
	h := transport.Handler(c, conf)
	result := make(chan int, 1)
	go func() { result <- req(h, "/v1/chat/completions", ui, payload("AI Gateway")).Code }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("no upstream")
	}
	s := c.ResourceSnapshot()
	if len(s.Leases) != 1 || s.Leases[0].Phase != "dispatched" {
		t.Fatal(s)
	}
	id := s.Leases[0].TaskID
	if w := req(h, "/v1/gateway/resources", inf, ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := req(h, "/v1/gateway/resources", ui, ""); w.Code != 200 || !strings.Contains(w.Body.String(), id) {
		t.Fatal(w.Code, w.Body.String())
	}
	cancel := func(key, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/v1/gateway/tasks/"+id+"/cancel", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := cancel(inf, ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := cancel(ui, "x"); w.Code != 400 {
		t.Fatal(w.Code)
	}
	if w := cancel(ui, ""); w.Code != 202 || !strings.Contains(w.Body.String(), "unconfirmed") {
		t.Fatal(w.Code, w.Body.String())
	}
	select {
	case status := <-result:
		if status != 409 {
			t.Fatal(status)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancel did not return")
	}
	s = c.ResourceSnapshot()
	if !s.RecoveryRequired || len(s.Leases) != 1 || s.Leases[0].Phase != "quarantined" {
		t.Fatal(s)
	}
	if w := cancel(ui, ""); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if e := c.Recover(); e != nil || len(c.ResourceSnapshot().Leases) != 0 {
		t.Fatal(e)
	}
}
