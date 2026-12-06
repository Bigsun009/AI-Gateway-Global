package transport_test

import (
	"aigateway/internal/core"
	"aigateway/internal/transport"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestQueuedHTTPAdmission(t *testing.T) {
	for _, cancelWaiting := range []bool{false, true} {
		t.Run(map[bool]string{false: "release", true: "cancel"}[cancelWaiting], func(t *testing.T) {
			entered, proceed := make(chan struct{}), make(chan struct{})
			var once sync.Once
			release := func() { once.Do(func() { close(proceed) }) }
			var calls atomic.Int32
			a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
				if calls.Add(1) == 1 {
					close(entered)
					select {
					case <-proceed:
					case <-r.Context().Done():
						return
					}
				}
				echo(w, r, b)
			})
			defer a.Close()
			defer release()
			b := fake(t, "real-agent", "h-key", echo)
			defer b.Close()
			conf := cfg(a, b)
			c := core.New(conf)
			h := transport.Handler(c, conf)
			first := make(chan int, 1)
			go func() { first <- req(h, "/v1/chat/completions", ui, payload("AI Gateway")).Code }()
			select {
			case <-entered:
			case <-time.After(time.Second):
				t.Fatal("first dispatch")
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			second := make(chan int, 1)
			go func() {
				r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(payload("AI Gateway"))).WithContext(ctx)
				r.Header.Set("Authorization", "Bearer "+ui)
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("X-Gateway-Queue", "1")
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				second <- w.Code
			}()
			end := time.Now().Add(2 * time.Second)
			for !c.ResourceSnapshot().Queue.AdmissionAttempt {
				if time.Now().After(end) {
					t.Fatal("no queue head")
				}
				time.Sleep(time.Millisecond)
			}
			if s := c.ResourceSnapshot(); len(s.Leases) != 1 || calls.Load() != 1 {
				t.Fatal(s, calls.Load())
			}
			if w := req(h, "/v1/chat/completions", ui, payload("AI Gateway")); w.Code != 429 {
				t.Fatal(w.Code)
			}
			if w := req(h, "/v1/gateway/telemetry", inf, ""); w.Code != 401 {
				t.Fatal(w.Code)
			}
			if w := req(h, "/v1/gateway/telemetry", ui, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "not_observed") {
				t.Fatal(w.Code, w.Body.String())
			}
			if cancelWaiting {
				cancel()
				select {
				case code := <-second:
					if code != 429 {
						t.Fatal(code)
					}
				case <-time.After(time.Second):
					t.Fatal("queued cancellation stuck")
				}
				if calls.Load() != 1 {
					t.Fatal("dispatched cancelled request")
				}
			}
			release()
			select {
			case code := <-first:
				if code != 200 {
					t.Fatal(code)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("first stuck")
			}
			if !cancelWaiting {
				select {
				case code := <-second:
					if code != 200 {
						t.Fatal(code)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("second stuck")
				}
				if calls.Load() != 2 {
					t.Fatal(calls.Load())
				}
			}
			if s := c.ResourceSnapshot(); s.RecoveryRequired || len(s.Leases) != 0 || s.Queue.AdmissionAttempt {
				t.Fatal(s)
			}
		})
	}
}
func TestQueueHeaderValidation(t *testing.T) {
	a := fake(t, "real-llm", "u-key", echo)
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	conf := cfg(a, b)
	h := transport.Handler(core.New(conf), conf)
	for _, v := range []struct {
		path, key, model string
		headers          []string
	}{{"/v1/chat/completions", ui, "AI Gateway", []string{"0"}}, {"/v1/chat/completions", ui, "AI Gateway", []string{"1", "1"}}, {"/v1/chat/completions", ui, "gateway-hermes", []string{"1"}}, {"/inference/v1/chat/completions", inf, "real-llm", []string{"1"}}} {
		r := httptest.NewRequest("POST", v.path, strings.NewReader(payload(v.model)))
		r.Header.Set("Authorization", "Bearer "+v.key)
		r.Header.Set("Content-Type", "application/json")
		for _, x := range v.headers {
			r.Header.Add("X-Gateway-Queue", x)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatal(v, w.Code, w.Body.String())
		}
	}
}
