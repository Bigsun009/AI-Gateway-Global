package modelinspect

import "strings"

// MemoryProfile is metadata-derived, not runtime measurement. Only a narrow
// known full-attention architecture contract supports the F16 KV calculation.
// Hybrid/recurrent/MLA and unknown geometries stay unknown.
type MemoryProfile struct {
	ContextLimit       uint64 `json:"context_limit,omitempty"`
	KVBytesPerTokenF16 uint64 `json:"kv_bytes_per_token_f16,omitempty"`
}

func memoryProfile(g *GGUFInfo, integratedMTP bool) MemoryProfile {
	var p MemoryProfile
	if g == nil {
		return p
	}
	a := strings.ToLower(g.Architecture)
	if n, ok := ggufMetaUintExact(g, a+".context_length"); ok {
		p.ContextLimit = n
	}
	if integratedMTP {
		return p
	}
	switch a {
	case "llama", "qwen2", "qwen3", "qwen3moe":
	default:
		return p
	}
	// Sliding-window/recurrent attention cannot be modelled as uniform full
	// attention from the following scalar keys alone.
	for k, v := range g.Metadata {
		lk := strings.ToLower(k)
		if strings.Contains(lk, "sliding_window") && v != "0" || strings.Contains(lk, "recurrent") || strings.Contains(lk, "kv_lora_rank") {
			return p
		}
	}
	read := func(k string) uint64 { v, _ := ggufMetaUintExact(g, a+"."+k); return v }
	layers, heads, kv, dim := read("block_count"), read("attention.head_count"), read("attention.head_count_kv"), read("embedding_length")
	if layers == 0 || layers > 4096 || heads == 0 || heads > 4096 || kv == 0 || kv > heads || heads%kv != 0 || dim == 0 || dim > 1<<20 {
		return p
	}
	key, val := read("attention.key_length"), read("attention.value_length")
	// For conventional architectures with no explicit lengths, embedding
	// width/head count is the documented geometry. Do not assume if uneven.
	if key == 0 || val == 0 {
		if dim%heads != 0 {
			return p
		}
		if key == 0 {
			key = dim / heads
		}
		if val == 0 {
			val = dim / heads
		}
	}
	if key == 0 || val == 0 || key > 65536 || val > 65536 {
		return p
	}
	p.KVBytesPerTokenF16 = layers * kv * (key + val) * 2
	return p
}
