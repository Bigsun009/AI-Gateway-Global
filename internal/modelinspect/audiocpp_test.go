// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func audioCppFixtureSpec(family string, withSidecars bool) string {
	files := map[string]string{}
	if withSidecars {
		files["config"] = "model:config.json"
		files["tokenizer"] = "model:tokenizer.json"
	}
	obj := map[string]any{
		"schema_version": 1,
		"family":         family,
		"display_name":   "AudioCpp Fixture",
		"category":       "asr",
		"tasks":          []string{"asr"},
		"modes":          []string{"offline"},
		"sources": []any{map[string]any{
			"format":  "gguf",
			"roots":   map[string]string{"model": ".", "weights": "$gguf"},
			"files":   files,
			"tensors": map[string]string{"weights": "weights:"},
		}},
	}
	b, _ := json.Marshal(obj)
	return string(b)
}

func fakeAudioCppGGUF(t *testing.T, path, family string, embedded []string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	spec := audioCppFixtureSpec(family, len(embedded) > 0)
	kv := uint64(7)
	if len(embedded) > 0 {
		kv += 2
	}
	_, _ = f.Write([]byte("GGUF"))
	_ = binary.Write(f, binary.LittleEndian, uint32(3))
	_ = binary.Write(f, binary.LittleEndian, uint64(0))
	_ = binary.Write(f, binary.LittleEndian, kv)
	writeKVString := func(k, v string) {
		writeStr(t, f, k)
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
		writeStr(t, f, v)
	}
	writeKVString("general.architecture", "audiocpp-fixture")
	writeKVString("general.name", "audio.cpp fixture")
	writeKVString("general.type", "model")
	writeStr(t, f, "audiocpp.model_spec.version")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
	_ = binary.Write(f, binary.LittleEndian, uint32(1))
	writeKVString("audiocpp.model_spec.family", family)
	writeKVString("audiocpp.model_spec.json", spec)
	if len(embedded) > 0 {
		writeStr(t, f, "audiocpp.embedded_files.names")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufArray))
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
		_ = binary.Write(f, binary.LittleEndian, uint64(len(embedded)))
		for _, x := range embedded {
			writeStr(t, f, x)
		}
		writeStr(t, f, "audiocpp.embedded_files.offsets")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufArray))
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint64))
		_ = binary.Write(f, binary.LittleEndian, uint64(len(embedded)+1))
		for i := 0; i <= len(embedded); i++ {
			_ = binary.Write(f, binary.LittleEndian, uint64(i*16))
		}
	}
	writeStr(t, f, "tokenizer.ggml.tokens")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufArray))
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	_ = binary.Write(f, binary.LittleEndian, uint64(4))
	for _, tok := range []string{"a", "b", "c", "</s>"} {
		writeStr(t, f, tok)
	}
}

func TestAudioCppEmbeddedSpecMissingSidecarFailsClosed(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "bad.gguf")
	fakeAudioCppGGUF(t, p, "parakeet_tdt", []string{"config.json"})
	an, err := NewApp().AnalyzeDeterministic(p)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid {
		t.Fatalf("missing embedded sidecar must fail closed: %+v", an.Findings)
	}
	if !hasFindingCode(an.Findings, "AUDIOCPP_SINGLE_RESOURCES") {
		t.Fatalf("expected resource error: %+v", an.Findings)
	}
}

func TestAudioCppFamilyMismatchFailsClosed(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "bad-family.gguf")
	spec := audioCppFixtureSpec("family_a", false)
	fakeGGUFWithMetadata(t, p, "bad", "fixture", "model", 4, map[string]string{"audiocpp.model_spec.version": "1", "audiocpp.model_spec.family": "family_b", "audiocpp.model_spec.json": spec})
	an, err := NewApp().AnalyzeDeterministic(p)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !hasFindingCode(an.Findings, "AUDIOCPP_GGUF_SPEC") {
		t.Fatalf("family mismatch must fail closed: %+v", an.Findings)
	}
}
