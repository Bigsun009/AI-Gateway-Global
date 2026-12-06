package canonical

import (
	"aigateway/internal/adapter"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

// ResponseBridge is request-scoped and does not store history or execute tools.
// A converted result is limited to MaxBody; output SSE to adapter.MaxResponse.
type ResponseBridge struct {
	req            Request
	id             string
	created        int64
	output         []map[string]any
	usage          map[string]any
	status, reason string
}

func NewResponseBridge(r Request) *ResponseBridge {
	var id [16]byte
	_, _ = rand.Read(id[:])
	return &ResponseBridge{req: r, id: "resp_" + hex.EncodeToString(id[:]), created: time.Now().Unix(), output: []map[string]any{}, status: "in_progress"}
}
func (b *ResponseBridge) itemID(prefix string, i int) string {
	return fmt.Sprintf("%s_%s_%d", prefix, b.id[5:], i)
}
func (b *ResponseBridge) snapshot() map[string]any {
	var incomplete, usage any
	if b.reason != "" {
		incomplete = map[string]any{"reason": b.reason}
	}
	if b.usage != nil {
		usage = b.usage
	}
	tools := make([]map[string]any, 0, len(b.req.Tools))
	for _, f := range b.req.Tools {
		v := map[string]any{"type": "function", "name": f.Name, "description": f.Description, "strict": f.Strict}
		if f.Parameters != nil {
			v["parameters"] = f.Parameters
		}
		tools = append(tools, v)
	}
	return map[string]any{"id": b.id, "object": "response", "created_at": b.created, "model": b.req.Model, "status": b.status, "output": b.output, "error": nil, "incomplete_details": incomplete, "usage": usage, "store": false, "tools": tools, "max_output_tokens": b.req.MaxOutputTokens, "previous_response_id": nil}
}
func part(text string) map[string]any {
	return map[string]any{"type": "output_text", "text": text, "annotations": []any{}, "logprobs": []any{}}
}
func (b *ResponseBridge) message(text, status string) map[string]any {
	return map[string]any{"id": b.itemID("msg", 0), "type": "message", "role": "assistant", "status": status, "content": []any{part(text)}}
}
func (b *ResponseBridge) finish(reason string, hasCalls bool) error {
	switch reason {
	case "stop":
		if hasCalls {
			return ErrInvalid
		}
		b.status = "completed"
	case "tool_calls":
		if !hasCalls {
			return ErrInvalid
		}
		b.status = "completed"
	case "length":
		if hasCalls {
			return ErrUnsupported
		}
		b.status = "incomplete"
		b.reason = "max_output_tokens"
	case "content_filter":
		if hasCalls {
			return ErrUnsupported
		}
		b.status = "incomplete"
		b.reason = "content_filter"
	default:
		return ErrUnsupported
	}
	return nil
}
func absent(raw json.RawMessage) bool {
	return len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}
func nonempty(raw json.RawMessage) bool {
	return !absent(raw) && !bytes.Equal(bytes.TrimSpace(raw), []byte(`""`)) && !bytes.Equal(bytes.TrimSpace(raw), []byte("[]"))
}
func (b *ResponseBridge) readUsage(raw json.RawMessage) error {
	if absent(raw) {
		return nil
	}
	var f fields
	if json.Unmarshal(raw, &f) != nil || f == nil {
		return ErrInvalid
	}
	v := map[string]any{}
	for from, to := range map[string]string{"prompt_tokens": "input_tokens", "completion_tokens": "output_tokens", "total_tokens": "total_tokens"} {
		var n int64
		if absent(f[from]) || json.Unmarshal(f[from], &n) != nil || n < 0 {
			return ErrInvalid
		}
		v[to] = n
	}
	a, z, total := v["input_tokens"].(int64), v["output_tokens"].(int64), v["total_tokens"].(int64)
	if a > total || z != total-a {
		return ErrInvalid
	}
	for _, k := range []struct {
		from, to, field string
		max             int64
	}{{"prompt_tokens_details", "input_tokens_details", "cached_tokens", a}, {"completion_tokens_details", "output_tokens_details", "reasoning_tokens", z}} {
		if absent(f[k.from]) {
			continue
		}
		var d fields
		if json.Unmarshal(f[k.from], &d) != nil || d == nil {
			return ErrInvalid
		}
		if absent(d[k.field]) {
			continue
		}
		var n int64
		if json.Unmarshal(d[k.field], &n) != nil || n < 0 || n > k.max {
			return ErrInvalid
		}
		v[k.to] = map[string]any{k.field: n}
	}
	b.usage = v
	return nil
}
func (b *ResponseBridge) readCalls(raw json.RawMessage) ([]Call, error) {
	if absent(raw) {
		return nil, nil
	}
	a, e := list(raw, MaxTools)
	if e != nil {
		return nil, e
	}
	out := make([]Call, 0, len(a))
	seen := map[string]bool{}
	allowed := map[string]bool{}
	for _, m := range b.req.Messages {
		for _, c := range m.Calls {
			seen[c.ID] = true
		}
	}
	for _, f := range b.req.Tools {
		allowed[f.Name] = true
	}
	for _, v := range a {
		f, e := object(v, "id", "type", "function")
		if e != nil {
			return nil, e
		}
		typ, e := str(f["type"])
		if e != nil || typ != "function" {
			return nil, ErrUnsupported
		}
		fn, e := object(f["function"], "name", "arguments")
		if e != nil {
			return nil, e
		}
		id, e1 := str(f["id"])
		name, e2 := str(fn["name"])
		args, e3 := str(fn["arguments"])
		if e1 != nil || e2 != nil || e3 != nil || seen[id] || !allowed[name] {
			return nil, ErrInvalid
		}
		c, e := call(id, name, args)
		if e != nil {
			return nil, e
		}
		seen[id] = true
		out = append(out, c)
	}
	return out, nil
}
func zeroIndex(raw json.RawMessage, required bool) error {
	if absent(raw) {
		if required {
			return ErrInvalid
		}
		return nil
	}
	var i int
	if json.Unmarshal(raw, &i) != nil || i != 0 {
		return ErrInvalid
	}
	return nil
}
func checkMessage(m fields) error {
	if !absent(m["role"]) {
		r, e := str(m["role"])
		if e != nil || r != "assistant" {
			return ErrInvalid
		}
	}
	for k, v := range m {
		switch k {
		case "role", "content", "tool_calls":
		default:
			if nonempty(v) {
				return ErrUnsupported
			}
		}
	}
	return nil
}
func (b *ResponseBridge) Convert(body []byte) ([]byte, error) {
	if e := validateJSON(body); e != nil {
		return nil, e
	}
	var f fields
	if json.Unmarshal(body, &f) != nil || !absent(f["error"]) {
		return nil, ErrInvalid
	}
	cs, e := list(f["choices"], 1)
	if e != nil || len(cs) != 1 {
		return nil, ErrInvalid
	}
	var choice fields
	if json.Unmarshal(cs[0], &choice) != nil || choice == nil {
		return nil, ErrInvalid
	}
	if e = zeroIndex(choice["index"], false); e != nil {
		return nil, e
	}
	if nonempty(choice["logprobs"]) {
		return nil, ErrUnsupported
	}
	var m fields
	if json.Unmarshal(choice["message"], &m) != nil || m == nil {
		return nil, ErrInvalid
	}
	if e = checkMessage(m); e != nil {
		return nil, e
	}
	text := ""
	if !absent(m["content"]) {
		text, e = str(m["content"])
		if e != nil {
			return nil, e
		}
	}
	calls, e := b.readCalls(m["tool_calls"])
	if e != nil {
		return nil, e
	}
	reason, e := str(choice["finish_reason"])
	if e != nil {
		return nil, e
	}
	if e = b.finish(reason, len(calls) > 0); e != nil {
		return nil, e
	}
	if absent(m["content"]) && len(calls) == 0 {
		return nil, ErrInvalid
	}
	if !absent(m["content"]) {
		b.output = append(b.output, b.message(text, b.status))
	}
	for _, c := range calls {
		b.output = append(b.output, map[string]any{"id": b.itemID("fc", len(b.output)), "type": "function_call", "status": "completed", "call_id": c.ID, "name": c.Name, "arguments": c.Arguments})
	}
	if e = b.readUsage(f["usage"]); e != nil {
		return nil, e
	}
	return boundedJSON(b.snapshot())
}
func boundedJSON(v any) ([]byte, error) {
	data, e := json.Marshal(v)
	if e != nil || len(data) > adapter.MaxResponse {
		return nil, ErrInvalid
	}
	return data, nil
}

// Stream uses the existing bounded SSE reader and emits actual text deltas.
// Successful/incomplete terminal events require a known finish reason AND DONE.
// Tool arguments are accumulated in a bounded buffer and published only after
// complete validation, never as executable partial arguments.
func (b *ResponseBridge) Stream(r io.Reader, emit func([]byte) error) error {
	return b.StreamCommitted(r, emit, nil)
}

// All final events (including complete function calls) are encoded and bounded
// before commit. No final event is published if durable settlement fails.
func (b *ResponseBridge) StreamCommitted(r io.Reader, emit func([]byte) error, commit func() error) error {
	seq, wire := 0, 0
	var final [][]byte
	staging := false
	event := func(typ string, f map[string]any) error {
		f["type"] = typ
		f["sequence_number"] = seq
		seq++
		p, e := boundedJSON(f)
		if e != nil {
			return e
		}
		n := len(p) + len(typ) + 17
		if n > adapter.MaxResponse-wire {
			return ErrInvalid
		}
		wire += n
		data := []byte("event: " + typ + "\ndata: " + string(p) + "\n\n")
		if staging {
			final = append(final, data)
			return nil
		}
		return emit(data)
	}
	started, finished, done, seenContent := false, false, false, false
	var text strings.Builder
	var tools streamTools
	var reason string
	begin := func() error {
		if started {
			return nil
		}
		started = true
		if e := event("response.created", map[string]any{"response": b.snapshot()}); e != nil {
			return e
		}
		if e := event("response.in_progress", map[string]any{"response": b.snapshot()}); e != nil {
			return e
		}
		return nil
	}
	textStarted := false
	beginText := func() error {
		if e := begin(); e != nil {
			return e
		}
		if textStarted {
			return nil
		}
		textStarted = true
		i := b.message("", "in_progress")
		i["content"] = []any{}
		if e := event("response.output_item.added", map[string]any{"output_index": 0, "item": i}); e != nil {
			return e
		}
		return event("response.content_part.added", map[string]any{"item_id": b.itemID("msg", 0), "output_index": 0, "content_index": 0, "part": part("")})
	}
	err := adapter.RelaySSE(r, func(raw []byte) error {
		var lines []string
		for _, l := range strings.Split(string(raw), "\n") {
			l = strings.TrimSuffix(l, "\r")
			if strings.HasPrefix(l, "data:") {
				lines = append(lines, strings.TrimPrefix(l[5:], " "))
			}
		}
		p := []byte(strings.TrimSpace(strings.Join(lines, "\n")))
		if len(p) == 0 {
			return nil
		}
		if bytes.Equal(p, []byte("[DONE]")) {
			if !finished {
				return ErrInvalid
			}
			done = true
			return nil
		}
		if e := validateJSON(p); e != nil {
			return e
		}
		var f fields
		if json.Unmarshal(p, &f) != nil || !absent(f["error"]) {
			return ErrInvalid
		}
		cs, e := list(f["choices"], 1)
		if e != nil {
			return e
		}
		if !absent(f["usage"]) {
			if b.usage != nil {
				return ErrInvalid
			}
			if !finished && len(cs) == 0 {
				return ErrInvalid
			}
			if e = b.readUsage(f["usage"]); e != nil {
				return e
			}
		}
		if len(cs) == 0 {
			if !finished || absent(f["usage"]) {
				return ErrInvalid
			}
			return nil
		}
		if finished {
			return ErrInvalid
		}
		var c fields
		if json.Unmarshal(cs[0], &c) != nil || c == nil {
			return ErrInvalid
		}
		if e = zeroIndex(c["index"], true); e != nil {
			return e
		}
		if nonempty(c["logprobs"]) {
			return ErrUnsupported
		}
		var m fields
		if json.Unmarshal(c["delta"], &m) != nil || m == nil {
			return ErrInvalid
		}
		if e = checkMessage(m); e != nil {
			return e
		}
		if nonempty(m["tool_calls"]) {
			if len(b.req.Tools) == 0 {
				return ErrUnsupported
			}
			if e := tools.add(m["tool_calls"], MaxBody-text.Len()); e != nil {
				return e
			}
		}
		if !absent(m["content"]) {
			s, e := str(m["content"])
			if e != nil || len(s) > MaxBody-text.Len()-tools.total {
				return ErrInvalid
			}
			seenContent = true
			text.WriteString(s)
			if s != "" {
				if e = beginText(); e != nil {
					return e
				}
				if e = event("response.output_text.delta", map[string]any{"item_id": b.itemID("msg", 0), "output_index": 0, "content_index": 0, "delta": s, "logprobs": []any{}}); e != nil {
					return e
				}
			}
		}
		if !absent(c["finish_reason"]) {
			reason, e = str(c["finish_reason"])
			if e != nil || reason == "" {
				return ErrInvalid
			}
			finished = true
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !done || !finished || (!seenContent && len(tools.calls) == 0) {
		return ErrInvalid
	}
	calls, e := tools.finish(b)
	if e != nil {
		return e
	}
	staging = true
	// Empty role/content priming is not a message when the output consists of calls only.
	if len(calls) == 0 || text.Len() > 0 {
		if e = beginText(); e != nil {
			return e
		}
	} else if e = begin(); e != nil {
		return e
	}
	if e = b.finish(reason, len(calls) > 0); e != nil {
		return e
	}
	if textStarted {
		s := text.String()
		m := b.message(s, b.status)
		b.output = append(b.output, m)
		if e = event("response.output_text.done", map[string]any{"item_id": b.itemID("msg", 0), "output_index": 0, "content_index": 0, "text": s, "logprobs": []any{}}); e != nil {
			return e
		}
		if e = event("response.content_part.done", map[string]any{"item_id": b.itemID("msg", 0), "output_index": 0, "content_index": 0, "part": part(s)}); e != nil {
			return e
		}
		if e = event("response.output_item.done", map[string]any{"output_index": 0, "item": m}); e != nil {
			return e
		}
	}
	for _, c := range calls {
		i := len(b.output)
		id := b.itemID("fc", i)
		m := map[string]any{"id": id, "type": "function_call", "status": "completed", "call_id": c.ID, "name": c.Name, "arguments": c.Arguments}
		initial := map[string]any{"id": id, "type": "function_call", "status": "in_progress", "call_id": c.ID, "name": c.Name, "arguments": ""}
		if e = event("response.output_item.added", map[string]any{"output_index": i, "item": initial}); e != nil {
			return e
		}
		if e = event("response.function_call_arguments.delta", map[string]any{"output_index": i, "item_id": id, "delta": c.Arguments}); e != nil {
			return e
		}
		if e = event("response.function_call_arguments.done", map[string]any{"output_index": i, "item_id": id, "arguments": c.Arguments, "name": c.Name}); e != nil {
			return e
		}
		if e = event("response.output_item.done", map[string]any{"output_index": i, "item": m}); e != nil {
			return e
		}
		b.output = append(b.output, m)
	}
	if e = event("response."+b.status, map[string]any{"response": b.snapshot()}); e != nil {
		return e
	}
	if commit != nil {
		if e = commit(); e != nil {
			return e
		}
	}
	for _, raw := range final {
		if e = emit(raw); e != nil {
			return e
		}
	}
	return nil
}

// A bounded collection indexed by Chat's function call index; no unbounded
// sparse allocation and no partial function item is exposed before DONE.
type streamCall struct {
	id, name  string
	typed     bool
	arguments strings.Builder
}
type streamTools struct {
	calls []*streamCall
	total int
}

func (t *streamTools) add(raw json.RawMessage, limit int) error {
	values, e := list(raw, MaxTools)
	if e != nil {
		return e
	}
	seen := map[int]bool{}
	for _, v := range values {
		// Providers commonly send explicit nulls for unchanged fields.
		var probe fields
		if json.Unmarshal(v, &probe) != nil || probe == nil {
			return ErrInvalid
		}
		for _, k := range []string{"id", "type", "function"} {
			if absent(probe[k]) {
				delete(probe, k)
			}
		}
		if !absent(probe["function"]) {
			var fn fields
			if json.Unmarshal(probe["function"], &fn) != nil || fn == nil {
				return ErrInvalid
			}
			for _, k := range []string{"name", "arguments"} {
				if absent(fn[k]) {
					delete(fn, k)
				}
			}
			probe["function"], _ = json.Marshal(fn)
		}
		data, _ := json.Marshal(probe)
		f, e := object(data, "index", "id", "type", "function")
		if e != nil {
			return e
		}
		var i int
		if absent(f["index"]) || json.Unmarshal(f["index"], &i) != nil || i < 0 || i >= MaxTools || i > len(t.calls) || seen[i] {
			return ErrInvalid
		}
		seen[i] = true
		if i == len(t.calls) {
			t.calls = append(t.calls, &streamCall{})
		}
		c := t.calls[i]
		if f["id"] != nil {
			s, e := str(f["id"])
			if e != nil || !ident(s) || c.id != "" && c.id != s {
				return ErrInvalid
			}
			c.id = s
		}
		if f["type"] != nil {
			s, e := str(f["type"])
			if e != nil || s != "function" {
				return ErrUnsupported
			}
			c.typed = true
		}
		if f["function"] != nil {
			fn, e := object(f["function"], "name", "arguments")
			if e != nil {
				return e
			}
			if fn["name"] != nil {
				s, e := str(fn["name"])
				if e != nil || !ident(s) || c.name != "" && c.name != s {
					return ErrInvalid
				}
				c.name = s
			}
			if fn["arguments"] != nil {
				s, e := str(fn["arguments"])
				if e != nil || len(s) > limit-t.total {
					return ErrInvalid
				}
				t.total += len(s)
				c.arguments.WriteString(s)
			}
		}
	}
	return nil
}
func (t *streamTools) finish(b *ResponseBridge) ([]Call, error) {
	if len(t.calls) == 0 {
		return nil, nil
	}
	values := make([]map[string]any, 0, len(t.calls))
	for _, c := range t.calls {
		if !c.typed {
			return nil, ErrInvalid
		}
		values = append(values, map[string]any{"type": "function", "id": c.id, "function": map[string]any{"name": c.name, "arguments": c.arguments.String()}})
	}
	raw, e := json.Marshal(values)
	if e != nil {
		return nil, e
	}
	return b.readCalls(raw)
}
