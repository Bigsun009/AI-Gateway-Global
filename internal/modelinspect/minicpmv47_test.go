// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func fakeMiniCPMV47MainGGUF(t *testing.T, path string, withMROPE bool) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tensors := []string{"token_embd.weight", "output_norm.weight", "output.weight", "blk.0.attn_q.weight", "blk.39.attn_q.weight"}
	kv := uint64(6)
	if withMROPE {
		kv++
	}
	_, _ = f.Write([]byte("GGUF"))
	_ = binary.Write(f, binary.LittleEndian, uint32(3))
	_ = binary.Write(f, binary.LittleEndian, uint64(len(tensors)))
	_ = binary.Write(f, binary.LittleEndian, kv)
	writeStr(t, f, "general.architecture")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, "qwen35moe")
	writeStr(t, f, "general.name")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, "MiniCPM-V-4.7-35B-A3B")
	writeStr(t, f, "general.type")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, "model")
	writeStr(t, f, "qwen35moe.block_count")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
	_ = binary.Write(f, binary.LittleEndian, uint32(40))
	writeStr(t, f, "qwen35moe.embedding_length")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
	_ = binary.Write(f, binary.LittleEndian, uint32(4096))
	if withMROPE {
		writeStr(t, f, "qwen35moe.rope.section_order")
		_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
		writeStr(t, f, "zyxt")
	}
	writeStr(t, f, "tokenizer.ggml.tokens")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufArray))
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	_ = binary.Write(f, binary.LittleEndian, uint64(64))
	for i := 0; i < 64; i++ {
		writeStr(t, f, fmt.Sprintf("tok%d", i))
	}
	for _, n := range tensors {
		writeStr(t, f, n)
		_ = binary.Write(f, binary.LittleEndian, uint32(1))
		_ = binary.Write(f, binary.LittleEndian, uint64(1))
		_ = binary.Write(f, binary.LittleEndian, uint32(0))
		_ = binary.Write(f, binary.LittleEndian, uint64(0))
	}
}

func fakeMiniCPMV47ProjectorGGUF(t *testing.T, path string, mode string, complete bool) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tensorNames := []string{"v.encoder.blk.0.attn_q.weight"}
	if complete {
		tensorNames = append(tensorNames, "v.tok_embd_sep")
	}
	_, _ = f.Write([]byte("GGUF"))
	_ = binary.Write(f, binary.LittleEndian, uint32(3))
	_ = binary.Write(f, binary.LittleEndian, uint64(len(tensorNames)))
	_ = binary.Write(f, binary.LittleEndian, uint64(5))
	writeStr(t, f, "general.architecture")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, "clip")
	writeStr(t, f, "general.name")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, "MiniCPM-V 4.7 vision projector")
	writeStr(t, f, "general.type")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	writeStr(t, f, "mmproj")
	writeStr(t, f, "clip.projector_type")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufString))
	if complete {
		writeStr(t, f, "minicpmv4_7")
	} else {
		writeStr(t, f, "minicpmv4_6")
	}
	writeStr(t, f, "clip.vision.projector.scale_factor")
	_ = binary.Write(f, binary.LittleEndian, uint32(ggufUint32))
	if mode == "4x" {
		_ = binary.Write(f, binary.LittleEndian, uint32(2))
	} else {
		_ = binary.Write(f, binary.LittleEndian, uint32(4))
	}
	for _, n := range tensorNames {
		writeStr(t, f, n)
		_ = binary.Write(f, binary.LittleEndian, uint32(2))
		_ = binary.Write(f, binary.LittleEndian, uint64(4))
		_ = binary.Write(f, binary.LittleEndian, uint64(4096))
		_ = binary.Write(f, binary.LittleEndian, uint32(0))
		_ = binary.Write(f, binary.LittleEndian, uint64(0))
	}
}

func makeMiniCPMV47Bundle(t *testing.T, withMROPE bool, projectors ...string) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "MiniCPM-V-4.7-35B-A3B")
	if err := os.MkdirAll(d, 0755); err != nil {
		t.Fatal(err)
	}
	fakeMiniCPMV47MainGGUF(t, filepath.Join(d, "MiniCPM-V-4_7-35B-A3B-Q4_K_M.gguf"), withMROPE)
	for _, mode := range projectors {
		name := "mmproj-model-f16.gguf"
		if mode == "4x" {
			name = "mmproj-model-f16-4x.gguf"
		}
		fakeMiniCPMV47ProjectorGGUF(t, filepath.Join(d, name), mode, true)
	}
	fakeSpeculativeGGUFWithLayers(t, filepath.Join(d, "dspark-MiniCPM-V-4_7-35B-A3B-F16.gguf"), "MiniCPM-V-4.7-35B-A3B DSpark", "dflash", "dflash", 64, []int32{3, 11, 19, 27, 35}, 4096, 32, true)
	return d
}

func TestMiniCPMV47MainMmproj4xDSparkBundle(t *testing.T) {
	d := makeMiniCPMV47Bundle(t, true, "4x")
	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.NeedsResolution {
		t.Fatalf("MiniCPM-V 4.7 bundle invalid: kind=%s findings=%+v comps=%+v", an.Kind, an.Findings, an.Components)
	}
	if an.Runtime != "llama.cpp" || an.Kind != "multimodal+draft-dspark" {
		t.Fatalf("unexpected runtime/kind: %s / %s", an.Runtime, an.Kind)
	}
	selected := map[string]bool{}
	for _, c := range an.Components {
		if c.Selected {
			selected[c.Name] = true
		}
	}
	for _, name := range []string{"MiniCPM-V-4_7-35B-A3B-Q4_K_M.gguf", "dspark-MiniCPM-V-4_7-35B-A3B-F16.gguf", "mmproj-model-f16-4x.gguf"} {
		if !selected[name] {
			t.Fatalf("required component not selected: %s; comps=%+v", name, an.Components)
		}
	}
	for _, code := range []string{"MINICPMV47_MROPE", "MINICPMV47_PROJECTOR_4X", "MINICPMV47_DSPARK", "MINICPMV47_LLAMA_BASELINE"} {
		if !hasFinding(an.Findings, code) {
			t.Fatalf("missing %s: %+v", code, an.Findings)
		}
	}
}

func TestMiniCPMV47OldMainWithoutMROPERejected(t *testing.T) {
	d := makeMiniCPMV47Bundle(t, false, "16x")
	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !hasFinding(an.Findings, "MINICPMV47_MROPE_ORDER_MISSING") {
		t.Fatalf("old conversion must fail closed: valid=%v findings=%+v", an.Valid, an.Findings)
	}
}

func TestMiniCPMV47OldProjectorRejected(t *testing.T) {
	d := filepath.Join(t.TempDir(), "MiniCPM-V-4.7-35B-A3B")
	_ = os.MkdirAll(d, 0755)
	fakeMiniCPMV47MainGGUF(t, filepath.Join(d, "MiniCPM-V-4_7-35B-A3B-Q4_K_M.gguf"), true)
	fakeMiniCPMV47ProjectorGGUF(t, filepath.Join(d, "mmproj-model-f16.gguf"), "16x", false)
	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || (!hasFinding(an.Findings, "MINICPMV47_PROJECTOR_TYPE") && !hasFinding(an.Findings, "MINICPMV47_PROJECTOR_SEPARATOR")) {
		t.Fatalf("legacy projector must fail: %+v", an.Findings)
	}
}

func TestMiniCPMV47MAXPrefers4xProjector(t *testing.T) {
	d := makeMiniCPMV47Bundle(t, true, "16x", "4x")
	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.NeedsResolution {
		t.Fatalf("official projector alternatives must resolve: %+v", an.Findings)
	}
	selected4x, excluded16x := false, false
	for _, c := range an.Components {
		if c.Name == "mmproj-model-f16-4x.gguf" {
			selected4x = c.Selected
		}
		if c.Name == "mmproj-model-f16.gguf" {
			excluded16x = !c.Selected && c.AlternativeGroup == "vision-projector"
		}
	}
	if !selected4x || !excluded16x {
		t.Fatalf("MAX must prefer 4x and preserve 16x as alternative: %+v", an.Components)
	}
}

func TestMiniCPMV47MixedImatrixQuantRecognized(t *testing.T) {
	d := filepath.Join(t.TempDir(), "MiniCPM-V-4.7-35B-A3B")
	if err := os.MkdirAll(d, 0755); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(d, "MiniCPM-V-4_7-35B-A3B-mix_q3gud_im.gguf")
	fakeMiniCPMV47MainGGUF(t, mainPath, true)
	fakeMiniCPMV47ProjectorGGUF(t, filepath.Join(d, "mmproj-model-f16.gguf"), "16x", true)
	a := NewApp()
	an, err := a.AnalyzeDeterministic(d)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid {
		t.Fatalf("mixed imatrix MiniCPM bundle invalid: %+v", an.Findings)
	}
	found := false
	for _, c := range an.Components {
		if c.Name == filepath.Base(mainPath) {
			found = c.Quant == "mix_q3gud_im" && c.Role == RoleMainModel
		}
	}
	if !found {
		t.Fatalf("mix_q3gud_im quant not recognized: %+v", an.Components)
	}
}
