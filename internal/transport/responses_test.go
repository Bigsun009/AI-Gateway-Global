package transport_test

import (
	"aigateway/internal/config"
	"aigateway/internal/core"
	"aigateway/internal/transport"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const responseReq = `{"model":"AI Gateway","store":false,"input":"Собери программу на Go"}`

func TestResponsesJSONAndAdmission(t *testing.T) {
	var calls atomic.Int32
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		calls.Add(1)
		if string(b["model"]) != `"real-llm"` || !strings.Contains(string(b["messages"]), "Собери") {
			t.Error("unexpected transformed request")
		}
		jsonResponse(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":"Готово"},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":3,"total_tokens":15}}`)
	})
	defer a.Close()
	hAgent := fake(t, "real-agent", "h-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		t.Error("unexpected agent dispatch")
	})
	defer hAgent.Close()
	c := cfg(a, hAgent)
	co := core.New(c)
	h := transport.Handler(co, c)
	for _, x := range []struct {
		path, key, body string
		status          int
	}{{"/v1/responses", inf, responseReq, 401}, {"/inference/v1/responses", inf, responseReq, 404}, {"/v1/responses", ui, strings.Replace(responseReq, "AI Gateway", config.AgentAlias, 1), 404}, {"/v1/responses", ui, strings.Replace(responseReq, `"store":false`, `"store":true`, 1), 400}, {"/v1/responses", ui, `{"model":"AI Gateway","store":false,"input":"x","stream":true,"tools":[{"type":"web_search"}]}`, 400}} {
		w := req(h, x.path, x.key, x.body)
		if w.Code != x.status {
			t.Errorf("got %d want %d: %s", w.Code, x.status, w.Body.String())
		}
	}
	if calls.Load() != 0 {
		t.Fatal("rejected requests dispatched")
	}
	w := req(h, "/v1/responses", ui, responseReq)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"completed"`) || !strings.Contains(w.Body.String(), "Готово") || !strings.Contains(w.Body.String(), `"input_tokens":12`) {
		t.Fatal(w.Code, w.Body.String())
	}
	if calls.Load() != 1 || co.Status().Uncertain || co.Status().UIActive {
		t.Fatal(co.Status())
	}
	if co.LastRequestAnalysis().Intent != "build" {
		t.Fatal(co.LastRequestAnalysis())
	}
}
func TestResponsesFunctionRoundTrip(t *testing.T) {
	var calls atomic.Int32
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		if calls.Add(1) == 1 {
			jsonResponse(w, `{"choices":[{"message":{"content":null,"tool_calls":[{"id":"call_a","type":"function","function":{"name":"inspect","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`)
			return
		}
		if !strings.Contains(string(b["messages"]), `"tool_call_id":"call_a"`) {
			t.Error("missing tool result")
		}
		jsonResponse(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
	})
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	co := core.New(c)
	h := transport.Handler(co, c)
	input := `{"model":"AI Gateway","store":false,"input":"inspect","tools":[{"type":"function","name":"inspect","strict":false}]}`
	w := req(h, "/v1/responses", ui, input)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var result struct {
		Output []json.RawMessage `json:"output"`
	}
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Output) != 1 {
		t.Fatal(w.Body.String())
	}
	next := fmt.Sprintf(`{"model":"AI Gateway","store":false,"input":[{"role":"user","content":"inspect"},%s,{"type":"function_call_output","call_id":"call_a","output":"done"}]}`, result.Output[0])
	w = req(h, "/v1/responses", ui, next)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "ok") || co.Status().Uncertain {
		t.Fatal(w.Code, w.Body.String(), co.Status())
	}
}
func TestResponsesStreamRealHTTP(t *testing.T) {
	for _, mode := range []string{"stop", "length", "broken", "extra"} {
		t.Run(mode, func(t *testing.T) {
			a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"Привет\"},\"finish_reason\":null}]}\n\n")
				w.(http.Flusher).Flush()
				if mode == "broken" {
					return
				}
				reason := mode
				if mode == "extra" {
					reason = "stop"
				}
				fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":%q}]}\n\n", reason)
				if mode == "extra" {
					fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"extra\"}}]}\n\n")
				}
				fmt.Fprint(w, "data: [DONE]\n\n")
			})
			defer a.Close()
			b := fake(t, "real-agent", "h-key", echo)
			defer b.Close()
			c := cfg(a, b)
			co := core.New(c)
			g := httptest.NewServer(transport.Handler(co, c))
			defer g.Close()
			q, _ := http.NewRequest("POST", g.URL+"/v1/responses", strings.NewReader(`{"model":"AI Gateway","store":false,"input":"x","stream":true}`))
			q.Header.Set("Authorization", "Bearer "+ui)
			q.Header.Set("Content-Type", "application/json")
			res, e := http.DefaultClient.Do(q)
			if e != nil {
				t.Fatal(e)
			}
			data, e := io.ReadAll(res.Body)
			res.Body.Close()
			s := string(data)
			if !strings.Contains(s, "response.output_text.delta") || !strings.Contains(s, "Привет") {
				t.Fatal(s)
			}
			if mode == "stop" || mode == "length" {
				want := "response.completed"
				if mode == "length" {
					want = "response.incomplete"
				}
				if e != nil || !strings.Contains(s, want) || co.Status().Uncertain {
					t.Fatal(e, s, co.Status())
				}
				seq := 0
				for _, line := range strings.Split(s, "\n") {
					if !strings.HasPrefix(line, "data: ") {
						continue
					}
					var event struct {
						Sequence int `json:"sequence_number"`
					}
					if json.Unmarshal([]byte(line[6:]), &event) != nil || event.Sequence != seq {
						t.Fatal("sequence", line)
					}
					seq++
				}
			} else {
				if e == nil || strings.Contains(s, "response.completed") || !co.Status().Uncertain {
					t.Fatal(e, s, co.Status())
				}
			}
		})
	}
}
func TestResponsesInvalidOutputQuarantine(t *testing.T) {
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		jsonResponse(w, `{"choices":[{"message":{"content":"x","reasoning_content":"unsupported"},"finish_reason":"stop"}]}`)
	})
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	co := core.New(c)
	h := transport.Handler(co, c)
	if w := req(h, "/v1/responses", ui, responseReq); w.Code != 502 || !co.Status().Uncertain {
		t.Fatal(w.Code, co.Status())
	}
	if w := req(h, "/v1/chat/completions", ui, payload("AI Gateway")); w.Code != 409 {
		t.Fatal(w.Code)
	}
}

func TestResponsesToolStream(t *testing.T) {
	for _, mode := range []string{"valid", "malformed", "unknown", "broken"} {
		t.Run(mode, func(t *testing.T) {
			a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
				w.Header().Set("Content-Type", "text/event-stream")
				name := "inspect"
				if mode == "unknown" {
					name = "other"
				}
				fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"\",\"tool_calls\":[{\"index\":0,\"id\":\"call_a\",\"type\":\"function\",\"function\":{\"name\":%q,\"arguments\":\"{\"}}]},\"finish_reason\":null}]}\n\n", name)
				w.(http.Flusher).Flush()
				if mode == "broken" {
					return
				}
				arg := `"path":"."}`
				if mode == "malformed" {
					arg = `broken`
				}
				fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":null,\"type\":null,\"function\":{\"name\":null,\"arguments\":%q}}]},\"finish_reason\":null}]}\n\n", arg)
				fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
			})
			defer a.Close()
			b := fake(t, "real-agent", "h-key", echo)
			defer b.Close()
			c := cfg(a, b)
			co := core.New(c)
			h := transport.Handler(co, c)
			w := req(h, "/v1/responses", ui, `{"model":"AI Gateway","store":false,"input":"x","stream":true,"tools":[{"type":"function","name":"inspect","strict":false}]}`)
			s := w.Body.String()
			if mode == "valid" {
				if w.Code != 200 || !strings.Contains(s, "response.function_call_arguments.done") || !strings.Contains(s, "response.completed") || strings.Contains(s, "response.output_text.delta") || co.Status().Uncertain {
					t.Fatal(w.Code, s, co.Status())
				}
			} else {
				if w.Code != 502 || strings.Contains(s, "response.function_call_arguments") || !co.Status().Uncertain {
					t.Fatal(w.Code, s, co.Status())
				}
			}
		})
	}
}

func TestCapabilitiesArePassiveAndScoped(t *testing.T) {
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		t.Error("capability query dispatched")
	})
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	co := core.New(c)
	h := transport.Handler(co, c)
	if w := req(h, "/v1/gateway/capabilities", inf, ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	w := req(h, "/v1/gateway/capabilities", ui, "")
	var v core.CapabilitySnapshot
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil || v.AutomaticRouting || len(v.Routes) != 5 || v.Version != 2 {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, r := range v.Routes {
		if r.ProviderQualification != "unverified" {
			t.Fatal(r)
		}
	}
}

func TestLegacyResponsesAliasNormalized(t *testing.T) {
	a := fake(t, "real-llm", "u-key", echo)
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	c := cfg(a, b)
	w := req(transport.Handler(core.New(c), c), "/v1/responses", ui, `{"model":"gateway-chat","store":false,"input":"test"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"model":"AI Gateway"`) || strings.Contains(w.Body.String(), `"model":"gateway-chat"`) {
		t.Fatal(w.Code, w.Body.String())
	}
}
