package transport_test

import (
	"aigateway/internal/core"
	"aigateway/internal/transport"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
)

func TestAuditIngressValidation(t *testing.T) {
	var calls atomic.Int32
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		calls.Add(1)
		echo(w, r, b)
	})
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	conf := cfg(a, b)
	c := core.New(conf)
	h := transport.Handler(c, conf)
	for _, x := range []struct{ path, key, body string }{
		{"/v1/chat/completions", ui, `{"model":"forbidden","model":"AI Gateway","messages":[{"role":"user","content":"first","content":"second"}]}`},
		{"/v1/responses", ui, `{"model":"forbidden","model":"AI Gateway","store":false,"input":"x"}`},
		{"/v1/chat/completions", ui, `{"model":"AI Gateway","messages":[{"role":"user","content":"x"}],"temperature":"not-a-number"}`},
		{"/inference/v1/chat/completions", inf, `{"model":"real-llm","messages":[{"role":"user","content":"x"}],"tools":true}`},
		{"/v1/chat/completions", ui, `{"model":"AI Gateway","messages":[{"role":"user","content":"x"}],"top_p":2}`},
		{"/v1/chat/completions", ui, `{"model":"gateway-hermes","messages":[{"role":"user","content":"x"}],"tools":[]}`},
	} {
		w := req(h, x.path, x.key, x.body)
		if w.Code != 400 {
			t.Fatalf("%s: %d %s", x.path, w.Code, w.Body.String())
		}
	}
	if calls.Load() != 0 || len(c.TaskSnapshot().Recent) != 0 || c.Status().Uncertain {
		t.Fatal("invalid request changed execution state")
	}
	if w := req(h, "/v1/gateway/tasks", inf, ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := req(h, "/v1/gateway/tasks", ui, ""); w.Code != 200 {
		t.Fatal(w.Code)
	}
}
func TestLegacyOptionsPreserved(t *testing.T) {
	a := fake(t, "real-llm", "u-key", func(w http.ResponseWriter, r *http.Request, b map[string]json.RawMessage) {
		for k, v := range map[string]string{"temperature": "0.5", "top_p": "0.8", "seed": "-4", "frequency_penalty": "-1", "presence_penalty": "0", "max_tokens": "100", "stop": `["END"]`, "parallel_tool_calls": "false", "tool_choice": `"none"`, "response_format": `{"type":"json_object"}`, "reasoning_effort": `"low"`, "tools": "[]"} {
			if string(b[k]) != v {
				t.Errorf("%s: %s != %s", k, b[k], v)
			}
		}
		echo(w, r, b)
	})
	defer a.Close()
	b := fake(t, "real-agent", "h-key", echo)
	defer b.Close()
	conf := cfg(a, b)
	h := transport.Handler(core.New(conf), conf)
	w := req(h, "/v1/chat/completions", ui, `{"model":"AI Gateway","messages":[{"role":"user","content":"x","name":"user_1"}],"temperature":0.5,"top_p":0.8,"seed":-4,"frequency_penalty":-1,"presence_penalty":0,"max_tokens":100,"stop":["END"],"parallel_tool_calls":false,"tool_choice":"none","response_format":{"type":"json_object"},"reasoning_effort":"low","tools":[]}`)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
}
