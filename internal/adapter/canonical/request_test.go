package canonical

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestEquivalentProtocols(t *testing.T) {
	chat := `{"model":"local","stream":true,"max_completion_tokens":256,"messages":[{"role":"developer","content":"Read-only"},{"role":"user","content":"Собери программу"},{"role":"assistant","content":null,"tool_calls":[{"type":"function","id":"call_a","function":{"name":"inspect","arguments":"{\"path\":\".\"}"}},{"type":"function","id":"call_b","function":{"name":"inspect","arguments":"{}"}}]},{"role":"tool","tool_call_id":"call_b","content":"B"},{"role":"tool","tool_call_id":"call_a","content":"A"}],"tools":[{"type":"function","function":{"name":"inspect","parameters":{"type":"object"},"strict":false}}]}`
	responses := `{"model":"local","store":false,"stream":true,"max_output_tokens":256,"instructions":"Read-only","input":[{"role":"user","content":[{"type":"input_text","text":"Собери программу"}]},{"type":"function_call","call_id":"call_a","name":"inspect","arguments":"{\"path\":\".\"}"},{"type":"function_call","call_id":"call_b","name":"inspect","arguments":"{}"},{"type":"function_call_output","call_id":"call_b","output":"B"},{"type":"function_call_output","call_id":"call_a","output":"A"}],"tools":[{"type":"function","name":"inspect","parameters":{"type":"object"},"strict":false}]}`
	a, e := DecodeChat([]byte(chat))
	if e != nil {
		t.Fatal(e)
	}
	b, e := DecodeResponses([]byte(responses))
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("different: %#v %#v", a, b)
	}
	encoded, e := EncodeChat(b)
	if e != nil {
		t.Fatal(e)
	}
	round, e := DecodeChat(encoded)
	if e != nil || !reflect.DeepEqual(a, round) {
		t.Fatal("roundtrip mismatch", e)
	}
	if len(a.Messages) != 5 || len(a.Messages[2].Calls) != 2 || a.Messages[3].CallID != "call_b" || a.Messages[4].CallID != "call_a" {
		t.Fatal(a)
	}
	if s, ok := a.LatestUser(); ok || s != "" {
		t.Fatal("tool output must not become user instruction")
	}
}
func TestTextAndOptions(t *testing.T) {
	a, e := DecodeResponses([]byte(`{"model":"local","store":false,"input":"Продолжай"}`))
	if e != nil {
		t.Fatal(e)
	}
	if s, ok := a.LatestUser(); !ok || s != "Продолжай" {
		t.Fatal(s, ok)
	}
	b, e := DecodeChat([]byte(`{"model":"m","max_tokens":42,"messages":[{"role":"user","content":[{"type":"text","text":"привет"}]}]}`))
	if e != nil || !b.LegacyMaxTokens || b.MaxOutputTokens == nil || *b.MaxOutputTokens != 42 {
		t.Fatal(b, e)
	}
}
func TestReject(t *testing.T) {
	for _, c := range []struct {
		name     string
		response bool
		input    string
		want     error
	}{
		{"duplicate model", false, `{"model":"a","model":"b","messages":[{"role":"user","content":"x"}]}`, ErrInvalid},
		{"duplicate nested", false, `{"model":"a","messages":[{"role":"user","role":"system","content":"x"}]}`, ErrInvalid},
		{"duplicate escaped", true, `{"model":"a","store":false,"\u0073tore":true,"input":"x"}`, ErrInvalid},
		{"unknown field", false, `{"model":"a","unknown_parameter":1,"messages":[{"role":"user","content":"x"}]}`, ErrUnsupported},
		{"previous response", true, `{"model":"a","store":false,"previous_response_id":"x","input":"y"}`, ErrUnsupported},
		{"store true", true, `{"model":"a","store":true,"input":"x"}`, ErrUnsupported},
		{"store omitted", true, `{"model":"a","input":"x"}`, ErrUnsupported},
		{"store null", true, `{"model":"a","store":null,"input":"x"}`, ErrInvalid},
		{"hosted tool", true, `{"model":"a","store":false,"input":"x","tools":[{"type":"web_search"}]}`, ErrUnsupported},
		{"implicit strict", true, `{"model":"a","store":false,"input":"x","tools":[{"type":"function","name":"test"}]}`, ErrUnsupported},
		{"reasoning", true, `{"model":"a","store":false,"input":[{"type":"reasoning"}]}`, ErrUnsupported},
		{"media", true, `{"model":"a","store":false,"input":[{"role":"user","content":[{"type":"input_image"}]}]}`, ErrUnsupported},
		{"multiple parts", true, `{"model":"a","store":false,"input":[{"role":"user","content":[{"type":"input_text","text":"x"},{"type":"input_text","text":"y"}]}]}`, ErrUnsupported},
		{"unknown tool output", true, `{"model":"a","store":false,"input":[{"type":"function_call_output","call_id":"a","output":"x"}]}`, ErrInvalid},
		{"unanswered tool", true, `{"model":"a","store":false,"input":[{"type":"function_call","call_id":"a","name":"f","arguments":"{}"}]}`, ErrInvalid},
		{"invalid arguments", true, `{"model":"a","store":false,"input":[{"type":"function_call","call_id":"a","name":"f","arguments":"[]"}]}`, ErrInvalid},
		{"duplicate args", true, `{"model":"a","store":false,"input":[{"type":"function_call","call_id":"a","name":"f","arguments":"{\"a\":1,\"a\":2}"}]}`, ErrInvalid},
		{"duplicate result", true, `{"model":"a","store":false,"input":[{"type":"function_call","call_id":"a","name":"f","arguments":"{}"},{"type":"function_call_output","call_id":"a","output":"x"},{"type":"function_call_output","call_id":"a","output":"y"}]}`, ErrInvalid},
		{"duplicate call", true, `{"model":"a","store":false,"input":[{"type":"function_call","call_id":"a","name":"f","arguments":"{}"},{"type":"function_call","call_id":"a","name":"f","arguments":"{}"}]}`, ErrInvalid},
		{"ambiguous limit", false, `{"model":"a","max_tokens":1,"max_completion_tokens":1,"messages":[{"role":"user","content":"x"}]}`, ErrInvalid},
		{"null user", false, `{"model":"a","messages":[{"role":"user","content":null}]}`, ErrInvalid},
		{"tool on user", false, `{"model":"a","messages":[{"role":"user","content":"x","tool_call_id":"c"}]}`, ErrInvalid},
		{"negative limit", true, `{"model":"a","store":false,"input":"x","max_output_tokens":-1}`, ErrInvalid},
		{"trailing object", true, `{"model":"a","store":false,"input":"x"}{}`, ErrInvalid},
		{"empty messages", false, `{"model":"a","messages":[]}`, ErrInvalid},
		{"invalid UTF8", true, "\xff", ErrInvalid},
		{"deep", true, strings.Repeat("[", MaxDepth+2) + strings.Repeat("]", MaxDepth+2), ErrInvalid},
		{"oversize", true, strings.Repeat(" ", MaxBody+1), ErrInvalid},
	} {
		t.Run(c.name, func(t *testing.T) {
			var e error
			if c.response {
				_, e = DecodeResponses([]byte(c.input))
			} else {
				_, e = DecodeChat([]byte(c.input))
			}
			if !errors.Is(e, c.want) {
				t.Fatalf("got %v want %v", e, c.want)
			}
		})
	}
}
func TestItemLimit(t *testing.T) {
	v := map[string]any{"model": "m", "store": false, "input": make([]any, MaxItems+1)}
	a := v["input"].([]any)
	for i := range a {
		a[i] = map[string]any{"role": "user", "content": "x"}
	}
	b, _ := json.Marshal(v)
	if _, e := DecodeResponses(b); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
}
func FuzzDecode(f *testing.F) {
	f.Add([]byte(`{"model":"m","store":false,"input":"привет"}`))
	f.Add([]byte(`{"model":"m","messages":[{"role":"user","content":"x"}]}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, d := range []func([]byte) (Request, error){DecodeChat, DecodeResponses} {
			r, e := d(b)
			if e == nil {
				if validateSequence(r) != nil || r.Model == "" {
					t.Fatal("invalid successful decode")
				}
				if _, ok := r.LatestUser(); ok && r.Messages[len(r.Messages)-1].Role != User {
					t.Fatal("wrong role")
				}
			}
		}
	})
}

func TestEncodeRejectInvalid(t *testing.T) {
	r := Request{Model: "m", Messages: []Message{{Role: User, Text: "x", CallID: "wrong"}}}
	if _, e := EncodeChat(r); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
	r.Messages = []Message{{Role: Tool, Text: "x", CallID: "unknown"}}
	if _, e := EncodeChat(r); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
}
