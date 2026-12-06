// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

type mossMetaValue struct {
	typ uint32
	s   string
	u32 uint32
	arr []string
}

func fakeMossGGUF(t *testing.T, path, name, arch string, meta map[string]mossMetaValue, tensors []string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_, _ = f.Write([]byte("GGUF"))
	_ = binary.Write(f, binary.LittleEndian, uint32(3))
	_ = binary.Write(f, binary.LittleEndian, uint64(len(tensors)))
	_ = binary.Write(f, binary.LittleEndian, uint64(2+len(meta)))
	putString := func(k, v string) {
		writeStr(t, f, k)
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
		writeStr(t, f, v)
	}
	putString("general.architecture", arch)
	putString("general.name", name)
	keys := make([]string, 0, len(meta))
	for k := range meta {
		keys = append(keys, k)
	}

	sortStrings(keys)
	for _, k := range keys {
		v := meta[k]
		writeStr(t, f, k)
		_ = binary.Write(f, binary.LittleEndian, v.typ)
		switch v.typ {
		case ggufString:
			writeStr(t, f, v.s)
		case ggufUint32:
			_ = binary.Write(f, binary.LittleEndian, v.u32)
		case ggufArray:
			_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
			_ = binary.Write(f, binary.LittleEndian, uint64(len(v.arr)))
			for _, s := range v.arr {
				writeStr(t, f, s)
			}
		default:
			t.Fatalf("unsupported fixture metadata type %d", v.typ)
		}
	}
	for _, n := range tensors {
		writeStr(t, f, n)
		_ = binary.Write(f, binary.LittleEndian, uint32(1))
		_ = binary.Write(f, binary.LittleEndian, uint64(1))
		_ = binary.Write(f, binary.LittleEndian, uint32(0))
		_ = binary.Write(f, binary.LittleEndian, uint64(0))
	}
}

func sortStrings(v []string) {
	for i := 1; i < len(v); i++ {
		for j := i; j > 0 && v[j] < v[j-1]; j-- {
			v[j], v[j-1] = v[j-1], v[j]
		}
	}
}

func mossCodecFixture(t *testing.T, dir, name string, sample, channels, nq uint32) string {
	p := filepath.Join(dir, name)
	fakeMossGGUF(t, p, "MOSS codec", "moss-audio-tokenizer-nano", map[string]mossMetaValue{
		"moss.at.sample_rate":    {typ: ggufUint32, u32: sample},
		"moss.at.channels":       {typ: ggufUint32, u32: channels},
		"moss.at.num_quantizers": {typ: ggufUint32, u32: nq},
		"moss.at.codebook_size":  {typ: ggufUint32, u32: 1024},
	}, []string{"encoder.conv.weight", "quantizer.codebook.weight", "decoder.conv.weight"})
	return p
}

func mossTokenizerFixture(t *testing.T, dir, name, kind string) string {
	p := filepath.Join(dir, name)
	fakeMossGGUF(t, p, "MOSS tokenizer", "moss-tokenizer", map[string]mossMetaValue{
		"tokenizer.model":  {typ: ggufString, s: kind},
		"tokenizer.tokens": {typ: ggufArray, arr: []string{"a", "b", "</s>"}},
	}, nil)
	return p
}

func mossLocalV15Fixture(t *testing.T, dir, name string) string {
	p := filepath.Join(dir, name)
	fakeMossGGUF(t, p, "MOSS-TTS Local v1.5", "moss-tts-local", map[string]mossMetaValue{
		"lc.sample_rate": {typ: ggufUint32, u32: 48000},
		"lc.n_vq":        {typ: ggufUint32, u32: 12},
		"lc.stereo":      {typ: ggufUint32, u32: 1},
		"lc.bare_heads":  {typ: ggufUint32, u32: 1},
		"local.arch":     {typ: ggufString, s: "gptj"},
	}, []string{"qwen3.blk.0.attn_q.weight", "local.blk.0.cattn.weight", "lc.embed.0.weight"})
	return p
}

func TestMossTTSPackageProfiles(t *testing.T) {
	cases := []struct {
		name, arch, kind, tok     string
		meta                      map[string]mossMetaValue
		tensors                   []string
		sample, channels, codecNQ uint32
	}{
		{"delay", "moss-tts-delay", "tts-moss-delay", "qwen2-bbpe", map[string]mossMetaValue{"moss.de.sample_rate": {typ: ggufUint32, u32: 24000}, "moss.de.n_vq": {typ: ggufUint32, u32: 32}}, []string{"qwen3.blk.0.attn_q.weight", "de.embed_tokens.weight"}, 24000, 1, 32},
		{"realtime", "moss-tts-rt", "tts-moss-realtime", "qwen2-bbpe", map[string]mossMetaValue{"rt.sample_rate": {typ: ggufUint32, u32: 24000}, "rt.rvq": {typ: ggufUint32, u32: 16}}, []string{"qwen3.blk.0.attn_q.weight", "rt.embed.0.weight", "rtl.blk.0.attn_q.weight"}, 24000, 1, 32},
		{"nano", "moss-tts-nano", "tts-moss-nano", "sp-unigram", map[string]mossMetaValue{"nano.sample_rate": {typ: ggufUint32, u32: 48000}, "nano.n_vq": {typ: ggufUint32, u32: 16}}, []string{"nano.embed.0.weight", "nano.head.text.weight"}, 48000, 2, 16},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			fakeMossGGUF(t, filepath.Join(d, "model-Q4_K_M.gguf"), "MOSS "+tc.name, tc.arch, tc.meta, tc.tensors)
			mossCodecFixture(t, d, "codec.gguf", tc.sample, tc.channels, tc.codecNQ)
			mossTokenizerFixture(t, d, "tokenizer.gguf", tc.tok)
			an, err := NewApp().AnalyzeDeterministic(d)
			if err != nil {
				t.Fatal(err)
			}
			if !an.Valid || an.Runtime != MossTTSRuntime || an.Kind != tc.kind {
				t.Fatalf("bad profile: %+v findings=%+v", an, an.Findings)
			}
		})
	}
}

func TestMossTTSMissingOrIncompatibleCompanionsFailClosed(t *testing.T) {
	t.Run("missing codec", func(t *testing.T) {
		d := t.TempDir()
		mossLocalV15Fixture(t, d, "model.gguf")
		mossTokenizerFixture(t, d, "tok.gguf", "qwen2-bbpe")
		an, err := NewApp().AnalyzeDeterministic(d)
		if err != nil {
			t.Fatal(err)
		}
		if an.Valid || !hasFindingCode(an.Findings, "MOSSTTS_CODEC_MISSING") {
			t.Fatalf("expected codec error: %+v", an.Findings)
		}
	})
	t.Run("wrong codec", func(t *testing.T) {
		d := t.TempDir()
		mossLocalV15Fixture(t, d, "model.gguf")
		mossCodecFixture(t, d, "codec.gguf", 24000, 1, 32)
		mossTokenizerFixture(t, d, "tok.gguf", "qwen2-bbpe")
		an, err := NewApp().AnalyzeDeterministic(d)
		if err != nil {
			t.Fatal(err)
		}
		if an.Valid || !hasFindingCode(an.Findings, "MOSSTTS_CODEC_MISSING") {
			t.Fatalf("expected incompatible codec error: %+v", an.Findings)
		}
	})
}

func TestMossNamedLlamaGGUFDoesNotBecomeMossTTSRuntime(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "MOSS-TTS-Q4_K_M.gguf")
	fakeGGUF(t, p, "MOSS TTS llama backend", "qwen3", 4)
	an, err := NewApp().AnalyzeDeterministic(p)
	if err != nil {
		t.Fatal(err)
	}
	if an.Runtime == MossTTSRuntime {
		t.Fatalf("name-only false positive: %+v", an)
	}
}
