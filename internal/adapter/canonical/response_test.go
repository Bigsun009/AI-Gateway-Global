package canonical

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestResponseReplayText(t *testing.T) {
	r, err := DecodeResponses([]byte(`{"model":"AI Gateway","store":false,"input":"hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	b := NewResponseBridge(r)
	data, e := b.Convert([]byte(`{"choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}]}`))
	if e != nil {
		t.Fatal(e)
	}
	var result struct {
		Output []json.RawMessage `json:"output"`
	}
	if json.Unmarshal(data, &result) != nil || len(result.Output) != 1 {
		t.Fatal(string(data))
	}
	req := `{"model":"AI Gateway","store":false,"input":[{"role":"user","content":"hi"},` + string(result.Output[0]) + `,{"role":"user","content":"next"}]}`
	v, e := DecodeResponses([]byte(req))
	if e != nil || len(v.Messages) != 3 || v.Messages[1].Text != "hello" {
		t.Fatal(v, e)
	}
	for _, bad := range []string{strings.Replace(req, `"status":"completed"`, `"status":"in_progress"`, 1), strings.Replace(req, `"annotations":[]`, `"annotations":[{}]`, 1)} {
		if _, e = DecodeResponses([]byte(bad)); e == nil {
			t.Fatal("accepted unsupported item")
		}
	}
}
func TestConvertRefusesInvalidTerminal(t *testing.T) {
	r := Request{Model: "AI Gateway"}
	for _, raw := range []string{`{"choices":[{"message":{"content":"x"},"finish_reason":"unknown"}]}`, `{"choices":[{"message":{"content":"x"},"finish_reason":"stop","finish_reason":"length"}]}`, `{"choices":[{"message":{"content":"x"},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":3,"total_tokens":14}}`, `{"choices":[{"message":{"content":"x"},"finish_reason":"stop"},{"message":{"content":"y"},"finish_reason":"stop"}]}`} {
		if _, e := NewResponseBridge(r).Convert([]byte(raw)); e == nil {
			t.Fatal(raw)
		}
	}
}
func FuzzConvertResponse(f *testing.F) {
	f.Add([]byte(`{"choices":[{"message":{"content":"hi"},"finish_reason":"stop"}]}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		data, e := NewResponseBridge(Request{Model: "AI Gateway"}).Convert(b)
		if e == nil && !json.Valid(data) {
			t.Fatal("invalid JSON")
		}
	})
}
