package modelinspect

import "testing"

func TestMemoryProfileNarrowContract(t *testing.T) {
	g := &GGUFInfo{Architecture: "llama", Metadata: map[string]string{"llama.context_length": "32768", "llama.block_count": "32", "llama.attention.head_count": "32", "llama.attention.head_count_kv": "8", "llama.embedding_length": "4096"}}
	p := memoryProfile(g, false)
	if p.KVBytesPerTokenF16 != 131072 || p.ContextLimit != 32768 {
		t.Fatal(p)
	}
	g.Metadata["llama.attention.sliding_window"] = "4096"
	if p = memoryProfile(g, false); p.KVBytesPerTokenF16 != 0 {
		t.Fatal(p)
	}
	delete(g.Metadata, "llama.attention.sliding_window")
	if p = memoryProfile(g, true); p.KVBytesPerTokenF16 != 0 {
		t.Fatal(p)
	}
	g.Architecture = "deepseek2"
	if p = memoryProfile(g, false); p.KVBytesPerTokenF16 != 0 {
		t.Fatal(p)
	}
}
