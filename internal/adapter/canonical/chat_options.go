package canonical

import (
	"encoding/json"
	"strings"
)

// ChatOptions is the validated compatibility subset of the original Chat API.
// Raw union values retain exact JSON, only after explicit structural validation.
type ChatOptions struct {
	Temperature       *float64        `json:"temperature,omitempty"`
	TopP              *float64        `json:"top_p,omitempty"`
	FrequencyPenalty  *float64        `json:"frequency_penalty,omitempty"`
	PresencePenalty   *float64        `json:"presence_penalty,omitempty"`
	Seed              *int64          `json:"seed,omitempty"`
	Stop              json.RawMessage `json:"stop,omitempty"`
	StreamOptions     json.RawMessage `json:"stream_options,omitempty"`
	ToolChoice        json.RawMessage `json:"tool_choice,omitempty"`
	ParallelToolCalls *bool           `json:"parallel_tool_calls,omitempty"`
	ResponseFormat    json.RawMessage `json:"response_format,omitempty"`
	ReasoningEffort   *string         `json:"reasoning_effort,omitempty"`
}

func (o ChatOptions) AgentForbidden() bool {
	return o.ToolChoice != nil || o.ParallelToolCalls != nil || o.ResponseFormat != nil || o.ReasoningEffort != nil
}
func decodeChatOptions(f fields, stream bool, functions []Function) (ChatOptions, error) {
	var o ChatOptions
	for _, p := range []struct {
		k        string
		dst      **float64
		min, max float64
	}{
		{"temperature", &o.Temperature, 0, 2}, {"top_p", &o.TopP, 0, 1}, {"frequency_penalty", &o.FrequencyPenalty, -2, 2}, {"presence_penalty", &o.PresencePenalty, -2, 2},
	} {
		if v := f[p.k]; v != nil {
			var n float64
			if json.Unmarshal(v, &n) != nil || n < p.min || n > p.max {
				return o, ErrInvalid
			}
			*p.dst = &n
		}
	}
	if v := f["seed"]; v != nil {
		var n int64
		if json.Unmarshal(v, &n) != nil {
			return o, ErrInvalid
		}
		o.Seed = &n
	}
	if v := f["stop"]; v != nil {
		if s, e := str(v); e == nil {
			if s == "" {
				return o, ErrInvalid
			}
		} else {
			a, e := list(v, 4)
			if e != nil || len(a) == 0 {
				return o, ErrInvalid
			}
			for _, x := range a {
				s, e := str(x)
				if e != nil || s == "" {
					return o, ErrInvalid
				}
			}
		}
		o.Stop = v
	}
	if v := f["stream_options"]; v != nil {
		if !stream {
			return o, ErrInvalid
		}
		m, e := object(v, "include_usage", "include_obfuscation")
		if e != nil {
			return o, e
		}
		for _, x := range m {
			var b bool
			if json.Unmarshal(x, &b) != nil {
				return o, ErrInvalid
			}
		}
		o.StreamOptions = v
	}
	if v := f["parallel_tool_calls"]; v != nil {
		var b bool
		if json.Unmarshal(v, &b) != nil {
			return o, ErrInvalid
		}
		o.ParallelToolCalls = &b
	}
	if v := f["tool_choice"]; v != nil {
		if s, e := str(v); e == nil {
			if s != "none" && s != "auto" && s != "required" {
				return o, ErrUnsupported
			}
			if s == "required" && len(functions) == 0 {
				return o, ErrInvalid
			}
		} else {
			m, e := object(v, "type", "function")
			if e != nil {
				return o, e
			}
			typ, e := str(m["type"])
			if e != nil || typ != "function" {
				return o, ErrUnsupported
			}
			fn, e := object(m["function"], "name")
			if e != nil {
				return o, e
			}
			name, e := str(fn["name"])
			if e != nil {
				return o, e
			}
			found := false
			for _, f := range functions {
				if f.Name == name {
					found = true
				}
			}
			if !found {
				return o, ErrInvalid
			}
		}
		o.ToolChoice = v
	}
	if v := f["response_format"]; v != nil {
		m, e := object(v, "type", "json_schema")
		if e != nil {
			return o, e
		}
		typ, e := str(m["type"])
		if e != nil {
			return o, e
		}
		switch typ {
		case "text", "json_object":
			if m["json_schema"] != nil {
				return o, ErrInvalid
			}
		case "json_schema":
			s, e := object(m["json_schema"], "name", "description", "schema", "strict")
			if e != nil {
				return o, e
			}
			name, e := str(s["name"])
			if e != nil || !ident(name) {
				return o, ErrInvalid
			}
			if _, e = optional(s, "description"); e != nil {
				return o, e
			}
			var schema map[string]json.RawMessage
			if json.Unmarshal(s["schema"], &schema) != nil || schema == nil {
				return o, ErrInvalid
			}
			if v := s["strict"]; v != nil {
				var b bool
				if json.Unmarshal(v, &b) != nil {
					return o, ErrInvalid
				}
			}
		default:
			return o, ErrUnsupported
		}
		o.ResponseFormat = v
	}
	if v := f["reasoning_effort"]; v != nil {
		s, e := str(v)
		if e != nil || len(s) > 32 || strings.TrimSpace(s) != s || s == "" {
			return o, ErrInvalid
		}
		o.ReasoningEffort = &s
	}
	return o, nil
}
