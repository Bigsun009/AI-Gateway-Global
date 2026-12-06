// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTextFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParakeetTDTv3RejectsMixedPrecision(t *testing.T) {
	root := t.TempDir()
	fakeONNX(t, filepath.Join(root, "encoder-model.int8.onnx"))
	fakeONNX(t, filepath.Join(root, "decoder_joint-model.onnx"))
	fakeONNX(t, filepath.Join(root, "nemo128.onnx"))
	writeTextFile(t, filepath.Join(root, "vocab.txt"), "a 0\n<blk> 1\n")
	writeTextFile(t, filepath.Join(root, "config.json"), `{"model_type":"nemo-conformer-tdt","features_size":128,"subsampling_factor":8}`)

	an, err := NewApp().AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid {
		t.Fatalf("mixed Parakeet precision must be rejected: %+v", an)
	}
	found := false
	for _, f := range an.Findings {
		if f.Code == "PARAKEET_TDT_V3_INCOMPLETE" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing mixed-precision/incomplete finding: %+v", an.Findings)
	}
}

func TestParakeetTDTv3FP32RequiresExternalEncoderData(t *testing.T) {
	root := t.TempDir()
	fakeONNX(t, filepath.Join(root, "encoder-model.onnx"))
	fakeONNX(t, filepath.Join(root, "decoder_joint-model.onnx"))
	fakeONNX(t, filepath.Join(root, "nemo128.onnx"))
	writeTextFile(t, filepath.Join(root, "vocab.txt"), "a 0\n<blk> 1\n")
	writeTextFile(t, filepath.Join(root, "config.json"), `{"model_type":"nemo-conformer-tdt","features_size":128,"subsampling_factor":8}`)

	an, err := NewApp().AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid {
		t.Fatal("Parakeet fp32 without encoder-model.onnx.data must be rejected")
	}

	writeTextFile(t, filepath.Join(root, "encoder-model.onnx.data"), "external-weights")
	an, err = NewApp().AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.SuggestedName != "Parakeet-TDT-0.6B-v3-FP32" {
		t.Fatalf("complete Parakeet fp32 should be valid: %+v", an)
	}
}

func TestGigaAMV3E2ERNNTYamlIsOptional(t *testing.T) {
	root := t.TempDir()
	fakeONNX(t, filepath.Join(root, "v3_e2e_rnnt_encoder.int8.onnx"))
	fakeONNX(t, filepath.Join(root, "v3_e2e_rnnt_decoder.int8.onnx"))
	fakeONNX(t, filepath.Join(root, "v3_e2e_rnnt_joint.int8.onnx"))
	writeTextFile(t, filepath.Join(root, "v3_e2e_rnnt_vocab.txt"), "▁ 0\nа 1\n<blk> 2\n")
	writeTextFile(t, filepath.Join(root, "config.json"), `{"model_type":"gigaam","version":"v3","features_size":64,"subsampling_factor":4,"max_tokens_per_step":3}`)

	an, err := NewApp().AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid {
		t.Fatalf("GigaAM must remain complete without YAML: %+v", an.Findings)
	}
	found := false
	for _, f := range an.Findings {
		if f.Code == "GIGAAM_V3_YAML_NOT_REQUIRED" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing YAML optional correction finding: %+v", an.Findings)
	}
}

func TestGigaAMV3E2ERNNTMissingJointRejected(t *testing.T) {
	root := t.TempDir()
	fakeONNX(t, filepath.Join(root, "v3_e2e_rnnt_encoder.int8.onnx"))
	fakeONNX(t, filepath.Join(root, "v3_e2e_rnnt_decoder.int8.onnx"))
	writeTextFile(t, filepath.Join(root, "v3_e2e_rnnt_vocab.txt"), "▁ 0\nа 1\n<blk> 2\n")
	writeTextFile(t, filepath.Join(root, "config.json"), `{"model_type":"gigaam","version":"v3","features_size":64,"subsampling_factor":4,"max_tokens_per_step":3}`)

	an, err := NewApp().AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid {
		t.Fatal("GigaAM E2E-RNNT without joint must be rejected")
	}
}
