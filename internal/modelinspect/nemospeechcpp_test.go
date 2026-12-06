// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func neMoASRFixture(t *testing.T, path, head string) {
	t.Helper()
	meta := map[string]mossMetaValue{
		"asr.head_type":                {typ: ggufString, s: head},
		"asr.preprocessor.sample_rate": {typ: ggufUint32, u32: 16000},
		"asr.tokenizer.type":           {typ: ggufString, s: "sentencepiece"},
	}
	tensors := []string{"encoder.layers.0.self_attn.linear_q.weight", "decoder.prediction.embed.weight"}
	if head == "rnnt" || head == "tdt" {
		tensors = append(tensors, "joint.enc.weight")
	}
	fakeMossGGUF(t, path, "NeMo Speech ASR", "asr", meta, tensors)
}

func neMoMagpieFixture(t *testing.T, path string) {
	t.Helper()
	fakeMossGGUF(t, path, "NVIDIA MagpieTTS multilingual 357M", "magpietts", map[string]mossMetaValue{
		"magpietts.tokenizer_profile":     {typ: ggufString, s: "v2607"},
		"magpietts.text_vocab_size":       {typ: ggufUint32, u32: 3359},
		"magpietts.audio_codebooks":       {typ: ggufUint32, u32: 8},
		"magpietts.audio_codebook_size":   {typ: ggufUint32, u32: 1024},
		"magpietts.frame_stacking_factor": {typ: ggufUint32, u32: 2},
		"magpietts.speaker_names":         {typ: ggufArray, arr: []string{"Aria", "Jason", "John", "Leo", "Sofia"}},
	}, []string{"encoder.layers.0.weight", "decoder.layers.0.weight", "local_transformer.layers.0.weight"})
}

func neMoCodecFixture(t *testing.T, path string) {
	t.Helper()
	fakeMossGGUF(t, path, "NVIDIA NeMo NanoCodec", "nemo-nano-codec", map[string]mossMetaValue{
		"nano_codec.sample_rate": {typ: ggufUint32, u32: 22050},
		"nano_codec.frame_rate":  {typ: ggufString, s: "21.5"},
	}, []string{"decoder.pre.weight", "decoder.post.weight", "quantizer.levels"})
}

func writeMagpieTokenizerV2607Fixture(t *testing.T, root string) {
	t.Helper()
	order := []string{
		"english_phoneme",
		"text_ce_tokenizer",
		"spanish_phoneme",
		"german_phoneme",
		"mandarin_phoneme",
		"japanese_phoneme",
		"portuguese_Brazilian_phoneme",
		"hindi_phoneme",
		"arabic_AE_chartokenizer",
		"arabic_SA_chartokenizer",
		"arabic_MSA_chartokenizer",
		"french_chartokenizer",
		"italian_chartokenizer",
		"vietnamese_chartokenizer",
		"korean_chartokenizer",
	}
	required := map[string]string{
		"english_phoneme":              "english.dict",
		"spanish_phoneme":              "spanish.dict",
		"german_phoneme":               "german.dict",
		"mandarin_phoneme":             "mandarin.dict",
		"portuguese_Brazilian_phoneme": "portuguese.dict",
		"hindi_phoneme":                "hindi.dict",
	}
	var b strings.Builder
	b.WriteString("nemo_version: 2.8.0rc0\n")
	b.WriteString("target: nemo.collections.tts.models.magpietts.MagpieTTSModel\n")
	b.WriteString("text_tokenizers:\n")
	for _, name := range order {
		b.WriteString("  " + name + ":\n")
		if asset := required[name]; asset != "" {
			b.WriteString("    phoneme_dict: nemo:" + asset + "\n")
		}
	}
	if err := os.WriteFile(filepath.Join(root, "model_config.yaml"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, asset := range required {
		if err := os.WriteFile(filepath.Join(root, asset), []byte("fixture\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNeMoSpeechASRStandalone(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "nemotron-asr.gguf")
	neMoASRFixture(t, p, "rnnt")
	an, err := NewApp().AnalyzeDeterministic(p)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.Runtime != NeMoSpeechRuntime || an.Kind != "nemo-speech-asr-rnnt" {
		t.Fatalf("bad ASR analysis: valid=%v runtime=%s kind=%s findings=%+v", an.Valid, an.Runtime, an.Kind, an.Findings)
	}
	if !hasFindingCode(an.Findings, "NEMOSPEECH_ASR_SINGLE") {
		t.Fatalf("missing standalone finding: %+v", an.Findings)
	}
}

func TestNeMoSpeechMagpieTokenizerContractRejectsBadLayoutAndMissingAsset(t *testing.T) {
	t.Run("bad tokenizer order", func(t *testing.T) {
		d := t.TempDir()
		neMoMagpieFixture(t, filepath.Join(d, "magpie-q8_0.gguf"))
		neMoCodecFixture(t, filepath.Join(d, "nano-codec-f16.gguf"))
		tok := filepath.Join(d, "tokenizer")
		if err := os.MkdirAll(tok, 0o755); err != nil {
			t.Fatal(err)
		}
		writeMagpieTokenizerV2607Fixture(t, tok)
		cfgPath := filepath.Join(tok, "model_config.yaml")
		cfg, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		bad := strings.Replace(string(cfg), "  english_phoneme:\n", "  __tmp__:\n", 1)
		bad = strings.Replace(bad, "  text_ce_tokenizer:\n", "  english_phoneme:\n", 1)
		bad = strings.Replace(bad, "  __tmp__:\n", "  text_ce_tokenizer:\n", 1)
		if err := os.WriteFile(cfgPath, []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		an, err := NewApp().AnalyzeDeterministic(d)
		if err != nil {
			t.Fatal(err)
		}
		if an.Valid || !hasFindingCode(an.Findings, "NEMOSPEECH_TTS_TOKENIZER_PROFILE") {
			t.Fatalf("expected tokenizer-layout rejection: valid=%v findings=%+v", an.Valid, an.Findings)
		}
	})

	t.Run("missing dictionary asset", func(t *testing.T) {
		d := t.TempDir()
		neMoMagpieFixture(t, filepath.Join(d, "magpie-q8_0.gguf"))
		neMoCodecFixture(t, filepath.Join(d, "nano-codec-f16.gguf"))
		tok := filepath.Join(d, "tokenizer")
		if err := os.MkdirAll(tok, 0o755); err != nil {
			t.Fatal(err)
		}
		writeMagpieTokenizerV2607Fixture(t, tok)
		if err := os.Remove(filepath.Join(tok, "hindi.dict")); err != nil {
			t.Fatal(err)
		}
		an, err := NewApp().AnalyzeDeterministic(d)
		if err != nil {
			t.Fatal(err)
		}
		if an.Valid || !hasFindingCode(an.Findings, "NEMOSPEECH_TTS_TOKENIZER_PROFILE") {
			t.Fatalf("expected missing-asset rejection: valid=%v findings=%+v", an.Valid, an.Findings)
		}
	})
}

func TestNeMoSpeechDoesNotHijackGenericNMTGGUF(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "riva-translate.gguf")
	fakeMossGGUF(t, p, "Riva Translate", "mistral", nil, []string{"token_embd.weight", "output.weight"})
	an, err := NewApp().AnalyzeDeterministic(p)
	if err != nil {
		t.Fatal(err)
	}
	if an.Runtime == NeMoSpeechRuntime {
		t.Fatalf("generic llama.cpp NMT must not be hijacked: %+v", an)
	}
	if !strings.EqualFold(an.Runtime, "llama.cpp") {
		t.Fatalf("runtime=%s", an.Runtime)
	}
}

func TestOrdinaryNemotronWithoutSALMStaysLlamaCPP(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "ordinary-nemotron.gguf")
	fakeMossGGUF(t, p, "Ordinary Nemotron", "nemotron_h_moe", nil, []string{"token_embd.weight", "output.weight"})
	an, err := NewApp().AnalyzeDeterministic(p)
	if err != nil {
		t.Fatal(err)
	}
	if an.Runtime == NeMoSpeechRuntime {
		t.Fatalf("ordinary Nemotron without SALM metadata must not be hijacked: %+v", an)
	}
	if !strings.EqualFold(an.Runtime, "llama.cpp") {
		t.Fatalf("runtime=%s", an.Runtime)
	}
}

func TestNeMoSALMRejectsForeignArchitecture(t *testing.T) {
	d := t.TempDir()
	fakeMossGGUF(t, filepath.Join(d, "foreign.gguf"), "foreign", "llama", map[string]mossMetaValue{
		"nemo_speech.speech_model":  {typ: ggufString, s: "encoder.gguf"},
		"nemo_speech.checkpoint_id": {typ: ggufString, s: "checkpoint-1"},
	}, []string{"token_embd.weight", "output.weight"})
	an, err := NewApp().AnalyzeDeterministic(filepath.Join(d, "foreign.gguf"))
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !hasFindingCode(an.Findings, "NEMOSPEECH_SALM_ARCH_MISMATCH") {
		t.Fatalf("foreign architecture with SALM metadata must fail: %+v", an.Findings)
	}
}

func TestNeMoSALMRejectsIncompleteMetadata(t *testing.T) {
	d := t.TempDir()
	fakeMossGGUF(t, filepath.Join(d, "incomplete.gguf"), "Nemotron", "nemotron_h_moe", map[string]mossMetaValue{
		"nemo_speech.speech_model": {typ: ggufString, s: "encoder.gguf"},
	}, []string{"token_embd.weight", "output.weight"})
	an, err := NewApp().AnalyzeDeterministic(filepath.Join(d, "incomplete.gguf"))
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !hasFindingCode(an.Findings, "NEMOSPEECH_GGUF_CONTRACT") {
		t.Fatalf("incomplete SALM metadata must fail: %+v", an.Findings)
	}
}

func TestNeMoSALMRejectsAmbiguousEncoderBasename(t *testing.T) {
	d := t.TempDir()
	checkpoint := "checkpoint-ambiguous"
	fakeMossGGUF(t, filepath.Join(d, "decoder.gguf"), "Nemotron", "nemotron_h", map[string]mossMetaValue{
		"nemo_speech.speech_model":  {typ: ggufString, s: "encoder.gguf"},
		"nemo_speech.checkpoint_id": {typ: ggufString, s: checkpoint},
	}, []string{"token_embd.weight", "output.weight"})
	for _, sub := range []string{"a", "b"} {
		p := filepath.Join(d, sub, "encoder.gguf")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		fakeMossGGUF(t, p, "PEE", "pee", map[string]mossMetaValue{
			"nemo_speech.checkpoint_id": {typ: ggufString, s: checkpoint},
			"nemo_speech.components":    {typ: ggufArray, arr: []string{"pee"}},
		}, []string{"asr.encoder.weight"})
	}
	an, err := NewApp().AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !hasFindingCode(an.Findings, "NEMOSPEECH_SALM_ENCODER_AMBIGUOUS") {
		t.Fatalf("ambiguous basename must fail: %+v", an.Findings)
	}
}

func TestNeMoSALMRejectsSubdirectoryPathUntilInteropAgreed(t *testing.T) {
	d := t.TempDir()
	fakeMossGGUF(t, filepath.Join(d, "decoder.gguf"), "Nemotron", "nemotron_h", map[string]mossMetaValue{
		"nemo_speech.speech_model":  {typ: ggufString, s: "speech/encoder.gguf"},
		"nemo_speech.checkpoint_id": {typ: ggufString, s: "checkpoint-1"},
	}, []string{"token_embd.weight", "output.weight"})
	an, err := NewApp().AnalyzeDeterministic(filepath.Join(d, "decoder.gguf"))
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !hasFindingCode(an.Findings, "NEMOSPEECH_SALM_PATH_UNSUPPORTED_INTEROP") {
		t.Fatalf("subdirectory speech_model must fail for P16 interop: %+v", an.Findings)
	}
}
