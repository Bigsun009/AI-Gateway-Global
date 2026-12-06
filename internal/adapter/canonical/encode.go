package canonical

import "encoding/json"

// EncodeChat maps an already decoded canonical request into the supported
// Chat Completions subset. It does not choose a provider, dispatch requests,
// or claim that the target supports these parameters. Core must qualify the
// target and decide whether conversion is allowed (including token semantics).
func EncodeChat(r Request) ([]byte, error) {
	if len(r.Messages) == 0 || len(r.Messages) > MaxItems || len(r.Tools) > MaxTools || r.LegacyMaxTokens && r.MaxOutputTokens == nil {
		return nil, ErrInvalid
	}
	messages := make([]map[string]any, 0, len(r.Messages))
	for _, m := range r.Messages {
		if len(m.Calls) > MaxTools || m.CallID != "" && m.Role != Tool || len(m.Calls) > 0 && m.Role != Assistant {
			return nil, ErrInvalid
		}
		v := map[string]any{"role": m.Role, "content": m.Text}
		if m.Name != "" {
			v["name"] = m.Name
		}
		if m.Role == Tool {
			v["tool_call_id"] = m.CallID
		}
		if len(m.Calls) > 0 {
			calls := make([]map[string]any, 0, len(m.Calls))
			for _, c := range m.Calls {
				calls = append(calls, map[string]any{"type": "function", "id": c.ID, "function": map[string]any{"name": c.Name, "arguments": c.Arguments}})
			}
			v["tool_calls"] = calls
			if m.Text == "" {
				v["content"] = nil
			}
		}
		messages = append(messages, v)
	}
	b := map[string]any{"model": r.Model, "messages": messages, "stream": r.Stream}
	if r.MaxOutputTokens != nil {
		k := "max_completion_tokens"
		if r.LegacyMaxTokens {
			k = "max_tokens"
		}
		b[k] = *r.MaxOutputTokens
	}
	if len(r.Tools) > 0 || r.ToolsPresent {
		ts := make([]map[string]any, 0, len(r.Tools))
		for _, f := range r.Tools {
			fn := map[string]any{"name": f.Name}
			if f.Description != "" {
				fn["description"] = f.Description
			}
			if f.Parameters != nil {
				fn["parameters"] = f.Parameters
			}
			if f.Strict != nil {
				fn["strict"] = *f.Strict
			}
			ts = append(ts, map[string]any{"type": "function", "function": fn})
		}
		b["tools"] = ts
	}
	opts, e := json.Marshal(r.ChatOptions)
	if e != nil {
		return nil, ErrInvalid
	}
	var extra map[string]json.RawMessage
	if json.Unmarshal(opts, &extra) != nil {
		return nil, ErrInvalid
	}
	for k, v := range extra {
		b[k] = v
	}
	out, e := json.Marshal(b)
	if e != nil {
		return nil, ErrInvalid
	}
	if _, e = DecodeChat(out); e != nil {
		return nil, e
	}
	return out, nil
}
