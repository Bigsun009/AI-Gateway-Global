// Package canonical defines the shared, stateless text/function subset of the
// Chat Completions and Responses ingress protocols. It never executes tools.
package canonical

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxBody = 2 << 20
const MaxItems = 512
const MaxTools = 128
const MaxDepth = 48

var ErrInvalid = errors.New("invalid canonical request")
var ErrUnsupported = errors.New("unsupported canonical request feature")

type Role string

const (
	System    Role = "system"
	Developer Role = "developer"
	User      Role = "user"
	Assistant Role = "assistant"
	Tool      Role = "tool"
)

type Call struct {
	ID        string
	Name      string
	Arguments string
}
type Message struct {
	Role   Role
	Text   string
	Calls  []Call
	CallID string
	Name   string // optional Chat participant name
}
type Function struct {
	Name        string
	Description string
	Parameters  json.RawMessage
	Strict      *bool
}
type Request struct {
	Model    string
	Messages []Message
	Tools    []Function
	Stream   bool
	// These are output-token limits, not estimates of available context.
	MaxOutputTokens *int
	// True only when the caller supplied the Chat Completions legacy max_tokens.
	LegacyMaxTokens bool
	ChatOptions     ChatOptions
	ToolsPresent    bool // preserve explicit empty Chat tools list
}

// Validate syntax, bounds, and duplicate keys before decoding into maps. JSON
// duplicate fields otherwise silently override the caller's earlier values.
func validateJSON(body []byte) error {
	if len(body) == 0 || len(body) > MaxBody || !utf8.Valid(body) {
		return ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	var walk func(int) error
	walk = func(depth int) error {
		if depth > MaxDepth {
			return ErrInvalid
		}
		t, e := d.Token()
		if e != nil {
			return ErrInvalid
		}
		switch t {
		case json.Delim('{'):
			seen := map[string]struct{}{}
			for d.More() {
				k, e := d.Token()
				if e != nil {
					return ErrInvalid
				}
				s, ok := k.(string)
				if !ok {
					return ErrInvalid
				}
				if _, ok := seen[s]; ok {
					return ErrInvalid
				}
				seen[s] = struct{}{}
				if e = walk(depth + 1); e != nil {
					return e
				}
			}
			t, e = d.Token()
			if e != nil || t != json.Delim('}') {
				return ErrInvalid
			}
		case json.Delim('['):
			for d.More() {
				if e = walk(depth + 1); e != nil {
					return e
				}
			}
			t, e = d.Token()
			if e != nil || t != json.Delim(']') {
				return ErrInvalid
			}
		}
		return nil
	}
	if e := walk(0); e != nil {
		return e
	}
	if _, e := d.Token(); e != io.EOF {
		return ErrInvalid
	}
	return nil
}

type fields map[string]json.RawMessage

func object(b []byte, keys ...string) (fields, error) {
	var f fields
	if json.Unmarshal(b, &f) != nil || f == nil {
		return nil, ErrInvalid
	}
	for k := range f {
		allowed := false
		for _, a := range keys {
			if k == a {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, ErrUnsupported
		}
	}
	for _, v := range f {
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return nil, ErrInvalid
		}
	}
	return f, nil
}
func str(b []byte) (string, error) {
	var s string
	if len(b) == 0 || bytes.Equal(bytes.TrimSpace(b), []byte("null")) || json.Unmarshal(b, &s) != nil {
		return "", ErrInvalid
	}
	return s, nil
}
func optional(f fields, k string) (string, error) {
	if f[k] == nil {
		return "", nil
	}
	return str(f[k])
}
func list(b []byte, max int) ([]json.RawMessage, error) {
	var a []json.RawMessage
	if json.Unmarshal(b, &a) != nil || a == nil || len(a) > max {
		return nil, ErrInvalid
	}
	return a, nil
}
func ident(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}
func role(s string) bool {
	return s == string(System) || s == string(Developer) || s == string(User) || s == string(Assistant) || s == string(Tool)
}
func base(f fields, maxField string) (Request, error) {
	var r Request
	var e error
	r.Model, e = str(f["model"])
	if e != nil || strings.TrimSpace(r.Model) == "" || strings.TrimSpace(r.Model) != r.Model || strings.IndexFunc(r.Model, unicode.IsControl) >= 0 || len(r.Model) > 512 {
		return r, ErrInvalid
	}
	if v := f["stream"]; v != nil {
		if json.Unmarshal(v, &r.Stream) != nil {
			return r, ErrInvalid
		}
	}
	if v := f[maxField]; v != nil {
		var n int
		if json.Unmarshal(v, &n) != nil || n <= 0 {
			return r, ErrInvalid
		}
		r.MaxOutputTokens = &n
	}
	return r, nil
}
func call(id, name, args string) (Call, error) {
	if !ident(id) || !ident(name) || len(args) > MaxBody {
		return Call{}, ErrInvalid
	} // Preserve argument string exactly, but require a JSON object.
	if validateJSON([]byte(args)) != nil {
		return Call{}, ErrInvalid
	}
	var f map[string]json.RawMessage
	if json.Unmarshal([]byte(args), &f) != nil || f == nil {
		return Call{}, ErrInvalid
	}
	return Call{id, name, args}, nil
}
func function(f fields) (Function, error) {
	var fn Function
	var e error
	fn.Name, e = str(f["name"])
	if e != nil || !ident(fn.Name) {
		return fn, ErrInvalid
	}
	fn.Description, e = optional(f, "description")
	if e != nil {
		return fn, e
	}
	if v := f["parameters"]; v != nil {
		var schema map[string]json.RawMessage
		if json.Unmarshal(v, &schema) != nil || schema == nil {
			return fn, ErrInvalid
		}
		fn.Parameters = bytes.Clone(v)
	}
	if v := f["strict"]; v != nil {
		var b bool
		if json.Unmarshal(v, &b) != nil {
			return fn, ErrInvalid
		}
		fn.Strict = &b
	}
	return fn, nil
}
func tools(b []byte, responses bool) ([]Function, error) {
	if b == nil {
		return nil, nil
	}
	items, e := list(b, MaxTools)
	if e != nil {
		return nil, e
	}
	out := make([]Function, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		var f fields
		if responses {
			f, e = object(item, "type", "name", "description", "parameters", "strict")
		} else {
			f, e = object(item, "type", "function")
		}
		if e != nil {
			return nil, e
		}
		typ, e := str(f["type"])
		if e != nil {
			return nil, e
		}
		if typ != "function" {
			return nil, ErrUnsupported
		}
		if !responses {
			f, e = object(f["function"], "name", "description", "parameters", "strict")
			if e != nil {
				return nil, e
			}
		}
		fn, e := function(f)
		if e != nil {
			return nil, e
		}
		if responses && fn.Strict == nil {
			return nil, ErrUnsupported // do not infer cross-protocol defaults
		}
		if seen[fn.Name] {
			return nil, ErrInvalid
		}
		seen[fn.Name] = true
		out = append(out, fn)
	}
	return out, nil
}
func textContent(b []byte, r Role, responses bool) (string, error) {
	if s, e := str(b); e == nil {
		return s, nil
	}
	a, e := list(b, MaxItems)
	if e != nil || len(a) == 0 {
		return "", ErrInvalid
	}
	if len(a) != 1 {
		return "", ErrUnsupported
	}
	var out strings.Builder
	for _, part := range a {
		var f fields
		if responses && r == Assistant {
			f, e = object(part, "type", "text", "annotations", "logprobs")
			if e == nil {
				for _, key := range []string{"annotations", "logprobs"} {
					if f[key] != nil && !bytes.Equal(bytes.TrimSpace(f[key]), []byte("[]")) {
						return "", ErrUnsupported
					}
				}
			}
		} else {
			f, e = object(part, "type", "text")
		}
		if e != nil {
			return "", e
		}
		typ, e := str(f["type"])
		if e != nil {
			return "", e
		}
		want := "text"
		if responses {
			want = "input_text"
			if r == Assistant {
				want = "output_text"
			}
		}
		if typ != want {
			return "", ErrUnsupported
		}
		s, e := str(f["text"])
		if e != nil {
			return "", e
		}
		out.WriteString(s)
	}
	return out.String(), nil
}
func validateSequence(r Request) error {
	if len(r.Messages) == 0 || len(r.Messages) > MaxItems {
		return ErrInvalid
	}
	pending := map[string]bool{}
	seen := map[string]bool{}
	for _, m := range r.Messages {
		if m.Role == Tool {
			if !pending[m.CallID] {
				return ErrInvalid
			}
			delete(pending, m.CallID)
			continue
		}
		if len(pending) > 0 {
			return ErrInvalid
		}
		for _, c := range m.Calls {
			if seen[c.ID] {
				return ErrInvalid
			}
			seen[c.ID] = true
			pending[c.ID] = true
		}
	}
	if len(pending) > 0 {
		return ErrInvalid
	}
	return nil
}

// DecodeChat accepts the validated text/function subset and legacy chat options.
func DecodeChat(body []byte) (Request, error) {
	if e := validateJSON(body); e != nil {
		return Request{}, e
	}
	f, e := object(body, "model", "messages", "stream", "tools", "max_completion_tokens", "max_tokens", "temperature", "top_p", "frequency_penalty", "presence_penalty", "seed", "stop", "stream_options", "tool_choice", "parallel_tool_calls", "response_format", "reasoning_effort")
	if e != nil {
		return Request{}, e
	}
	if f["max_tokens"] != nil && f["max_completion_tokens"] != nil {
		return Request{}, ErrInvalid
	}
	maxField := "max_completion_tokens"
	if f["max_tokens"] != nil {
		maxField = "max_tokens"
	}
	r, e := base(f, maxField)
	if e != nil {
		return Request{}, e
	}
	r.LegacyMaxTokens = maxField == "max_tokens"
	r.Tools, e = tools(f["tools"], false)
	if e != nil {
		return Request{}, e
	}
	r.ToolsPresent = f["tools"] != nil
	r.ChatOptions, e = decodeChatOptions(f, r.Stream, r.Tools)
	if e != nil {
		return Request{}, e
	}
	items, e := list(f["messages"], MaxItems)
	if e != nil {
		return Request{}, e
	}
	for _, item := range items {
		// Chat assistant tool calls often carry content:null; this one null is valid.
		var tmp fields
		if json.Unmarshal(item, &tmp) != nil || tmp == nil {
			return Request{}, ErrInvalid
		}
		if bytes.Equal(bytes.TrimSpace(tmp["content"]), []byte("null")) {
			if s, _ := str(tmp["role"]); s != "assistant" || tmp["tool_calls"] == nil {
				return Request{}, ErrInvalid
			}
			delete(tmp, "content")
			item, _ = json.Marshal(tmp)
		}
		m, e := object(item, "role", "content", "tool_calls", "tool_call_id", "name")
		if e != nil {
			return Request{}, e
		}
		s, e := str(m["role"])
		if e != nil || !role(s) {
			return Request{}, ErrInvalid
		}
		v := Message{Role: Role(s)}
		if m["name"] != nil {
			v.Name, e = str(m["name"])
			if e != nil || !ident(v.Name) {
				return Request{}, ErrInvalid
			}
		}
		if m["content"] != nil {
			v.Text, e = textContent(m["content"], v.Role, false)
			if e != nil {
				return Request{}, e
			}
		} else if v.Role != Assistant || m["tool_calls"] == nil {
			return Request{}, ErrInvalid
		}
		if m["tool_calls"] != nil {
			if v.Role != Assistant {
				return Request{}, ErrInvalid
			}
			cs, e := list(m["tool_calls"], MaxTools)
			if e != nil || len(cs) == 0 {
				return Request{}, ErrInvalid
			}
			for _, c := range cs {
				cf, e := object(c, "id", "type", "function")
				if e != nil {
					return Request{}, e
				}
				typ, e := str(cf["type"])
				if e != nil || typ != "function" {
					return Request{}, ErrUnsupported
				}
				fn, e := object(cf["function"], "name", "arguments")
				if e != nil {
					return Request{}, e
				}
				id, e1 := str(cf["id"])
				name, e2 := str(fn["name"])
				args, e3 := str(fn["arguments"])
				if e1 != nil || e2 != nil || e3 != nil {
					return Request{}, ErrInvalid
				}
				c, e := call(id, name, args)
				if e != nil {
					return Request{}, e
				}
				v.Calls = append(v.Calls, c)
			}
		}
		if v.Role == Tool {
			v.CallID, e = str(m["tool_call_id"])
			if e != nil || !ident(v.CallID) {
				return Request{}, ErrInvalid
			}
		} else if m["tool_call_id"] != nil {
			return Request{}, ErrInvalid
		}
		r.Messages = append(r.Messages, v)
	}
	if e = validateSequence(r); e != nil {
		return Request{}, e
	}
	return r, nil
}

// DecodeResponses handles stateless text and function-call history only.
// Server-managed state, hosted tools, reasoning items, media, and other fields
// are explicitly rejected, not silently dropped.
func DecodeResponses(body []byte) (Request, error) {
	if e := validateJSON(body); e != nil {
		return Request{}, e
	}
	f, e := object(body, "model", "input", "instructions", "stream", "tools", "max_output_tokens", "store")
	if e != nil {
		return Request{}, e
	}
	if f["store"] == nil {
		return Request{}, ErrUnsupported // stateless contract requires explicit opt-out
	}
	if v := f["store"]; v != nil {
		var b bool
		if json.Unmarshal(v, &b) != nil {
			return Request{}, ErrInvalid
		}
		if b {
			return Request{}, ErrUnsupported
		}
	}
	r, e := base(f, "max_output_tokens")
	if e != nil {
		return Request{}, e
	}
	r.ToolsPresent = f["tools"] != nil
	r.Tools, e = tools(f["tools"], true)
	if e != nil {
		return Request{}, e
	}
	if v := f["instructions"]; v != nil {
		s, e := str(v)
		if e != nil {
			return Request{}, e
		}
		r.Messages = append(r.Messages, Message{Role: Developer, Text: s})
	}
	if s, e := str(f["input"]); e == nil {
		r.Messages = append(r.Messages, Message{Role: User, Text: s})
	} else {
		items, e := list(f["input"], MaxItems)
		if e != nil || len(items) == 0 {
			return Request{}, ErrInvalid
		}
		for _, item := range items {
			var probe fields
			if json.Unmarshal(item, &probe) != nil || probe == nil {
				return Request{}, ErrInvalid
			}
			typ := "message"
			if probe["type"] != nil {
				typ, e = str(probe["type"])
				if e != nil {
					return Request{}, e
				}
			}
			switch typ {
			case "message":
				m, e := object(item, "type", "role", "content", "id", "status")
				if e != nil {
					return Request{}, e
				}
				s, e := str(m["role"])
				if e != nil || !role(s) || s == string(Tool) {
					return Request{}, ErrInvalid
				}
				if e = validateReplayMeta(m); e != nil {
					return Request{}, e
				}
				if s != "assistant" && (m["id"] != nil || m["status"] != nil) {
					return Request{}, ErrUnsupported
				}
				v := Message{Role: Role(s)}
				v.Text, e = textContent(m["content"], v.Role, true)
				if e != nil {
					return Request{}, e
				}
				r.Messages = append(r.Messages, v)
			case "function_call":
				m, e := object(item, "type", "call_id", "name", "arguments", "id", "status")
				if e != nil {
					return Request{}, e
				}
				if e = validateReplayMeta(m); e != nil {
					return Request{}, e
				}
				id, e1 := str(m["call_id"])
				name, e2 := str(m["name"])
				args, e3 := str(m["arguments"])
				if e1 != nil || e2 != nil || e3 != nil {
					return Request{}, ErrInvalid
				}
				c, e := call(id, name, args)
				if e != nil {
					return Request{}, e
				}
				n := len(r.Messages)
				if n > 0 && r.Messages[n-1].Role == Assistant && len(r.Messages[n-1].Calls) > 0 {
					if len(r.Messages[n-1].Calls) >= MaxTools {
						return Request{}, ErrInvalid
					}
					r.Messages[n-1].Calls = append(r.Messages[n-1].Calls, c)
				} else {
					r.Messages = append(r.Messages, Message{Role: Assistant, Calls: []Call{c}})
				}
			case "function_call_output":
				m, e := object(item, "type", "call_id", "output")
				if e != nil {
					return Request{}, e
				}
				id, e1 := str(m["call_id"])
				s, e2 := str(m["output"])
				if e1 != nil || e2 != nil || !ident(id) {
					return Request{}, ErrInvalid
				}
				r.Messages = append(r.Messages, Message{Role: Tool, Text: s, CallID: id})
			default:
				return Request{}, ErrUnsupported
			}
		}
	}
	if e = validateSequence(r); e != nil {
		return Request{}, e
	}
	return r, nil
}

// Only complete response items may be replayed. Item IDs are not session IDs
// or authorization tokens; no server-side lookup is performed.
func validateReplayMeta(f fields) error {
	if f["id"] != nil {
		id, e := str(f["id"])
		if e != nil || !ident(id) {
			return ErrInvalid
		}
	}
	if f["status"] != nil {
		status, e := str(f["status"])
		if e != nil {
			return e
		}
		if status != "completed" {
			return ErrUnsupported
		}
	}
	return nil
}

// LatestUser returns only the final message if it is a user message. A tool
// result or agent callback must not re-trigger an earlier user request.
func (r Request) LatestUser() (string, bool) {
	if len(r.Messages) == 0 {
		return "", false
	}
	m := r.Messages[len(r.Messages)-1]
	if m.Role != User {
		return "", false
	}
	return m.Text, true
}

// ErrorCode avoids reflecting request data in diagnostics.
func ErrorCode(e error) string {
	switch {
	case errors.Is(e, ErrUnsupported):
		return "unsupported_feature"
	case errors.Is(e, ErrInvalid):
		return "invalid_request"
	default:
		return "internal_error"
	}
}
