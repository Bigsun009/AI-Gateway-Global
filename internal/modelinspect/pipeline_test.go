// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeSafetensors(t *testing.T, path string, tensors ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := map[string]any{}
	for _, name := range tensors {
		raw[name] = map[string]any{"dtype": "F16", "shape": []int{1}, "data_offsets": []int{0, 0}}
	}
	h, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := binary.Write(f, binary.LittleEndian, uint64(len(h))); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(h); err != nil {
		t.Fatal(err)
	}
}

func TestFlux2KleinMixedPipelineRecognized(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "flux-2-klein-4b-Q8_0.gguf"), "FLUX.2-klein-4B", "flux2", 0)
	fakeGGUF(t, filepath.Join(root, "Qwen3-4B-Q8_0.gguf"), "Qwen3-4B", "qwen3", 32)
	fakeSafetensors(t, filepath.Join(root, "flux2-vae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.Kind != "image-generation-pipeline" || an.Runtime != "stable-diffusion.cpp" || an.Family != "flux2-klein" {
		t.Fatalf("wrong pipeline identity: %+v", an)
	}
	got := map[string]int{}
	for _, c := range an.Components {
		if c.Selected {
			got[c.Role]++
		}
	}
	if got[RoleDiffusionModel] != 1 || got[RoleTextEncoder] != 1 || got[RoleVAE] != 1 {
		t.Fatalf("wrong role graph: %+v", got)
	}
}

func TestFlux2KleinMissingVAERejected(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "flux-2-klein-4b-Q8_0.gguf"), "FLUX.2-klein-4B", "flux2", 0)
	fakeGGUF(t, filepath.Join(root, "Qwen3-4B-Q8_0.gguf"), "Qwen3-4B", "qwen3", 32)
	app := &App{}
	an, err := app.AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid {
		t.Fatalf("missing VAE must be rejected")
	}
	found := false
	for _, f := range an.Findings {
		if f.Code == "PIPELINE_REQUIRED_COMPONENT" && strings.Contains(f.Message, "vae") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing VAE finding absent: %+v", an.Findings)
	}
}

func TestFlux1RequiresTwoDifferentTextEncoders(t *testing.T) {
	root := t.TempDir()
	fakeSafetensors(t, filepath.Join(root, "flux1-dev.safetensors"), "double_blocks.0.img_attn.qkv.weight")
	fakeSafetensors(t, filepath.Join(root, "ae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	fakeSafetensors(t, filepath.Join(root, "clip_l.safetensors"), "text_model.encoder.layers.0.self_attn.q_proj.weight")
	fakeSafetensors(t, filepath.Join(root, "t5xxl_fp16.safetensors"), "encoder.block.0.layer.0.SelfAttention.q.weight", "shared.weight")
	app := &App{}
	an, err := app.AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid {
		t.Fatalf("FLUX.1 role graph invalid: %+v", an.Findings)
	}
	if pipelineLogicalCount(an.Components, RoleTextEncoder, "clip-l") != 1 || pipelineLogicalCount(an.Components, RoleTextEncoder, "t5xxl") != 1 {
		t.Fatalf("FLUX.1 text encoder roles wrong: %+v", an.Components)
	}
}

func TestPipelineSafetensorsShardsAreOneLogicalComponent(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "flux-2-klein-4b-Q8_0.gguf"), "FLUX.2-klein-4B", "flux2", 0)
	fakeSafetensors(t, filepath.Join(root, "text_encoder", "model-00001-of-00002.safetensors"), "model.embed_tokens.weight")
	fakeSafetensors(t, filepath.Join(root, "text_encoder", "model-00002-of-00002.safetensors"), "model.layers.0.self_attn.q_proj.weight")
	if err := os.WriteFile(filepath.Join(root, "text_encoder", "config.json"), []byte(`{"model_type":"qwen3","architectures":["Qwen3ForCausalLM"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "text_encoder", "model.safetensors.index.json"), []byte(`{"weight_map":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeSafetensors(t, filepath.Join(root, "vae", "diffusion_pytorch_model.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	app := &App{}
	an, err := app.AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid {
		t.Fatalf("sharded pipeline invalid: %+v", an.Findings)
	}
	if n := pipelineLogicalCount(an.Components, RoleTextEncoder, "qwen3"); n != 1 {
		t.Fatalf("shards + config must form one logical Qwen3 text encoder, got %d / %+v", n, an.Components)
	}
}

func TestFlux2Klein4BRejectsQwen3_8B(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "flux-2-klein-4b-Q8_0.gguf"), "FLUX.2-klein-4B", "flux2", 0)
	fakeGGUF(t, filepath.Join(root, "Qwen3-8B-Q8_0.gguf"), "Qwen3-8B", "qwen3", 32)
	fakeSafetensors(t, filepath.Join(root, "flux2_ae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid {
		t.Fatalf("4B Klein with Qwen3-8B must be rejected: %+v", an)
	}
	if an.PipelineRecipe != "flux2-klein-4b" {
		t.Fatalf("wrong recipe %q", an.PipelineRecipe)
	}
}

func TestFlux2Klein9BRequiresQwen3_8B(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "flux-2-klein-9b-Q6_K.gguf"), "FLUX.2-klein-9B", "flux2", 0)
	fakeGGUF(t, filepath.Join(root, "Qwen3-8B-Q8_0.gguf"), "Qwen3-8B", "qwen3", 32)
	fakeSafetensors(t, filepath.Join(root, "flux2_ae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid {
		t.Fatalf("9B Klein + Qwen3-8B must be valid: %+v", an.Findings)
	}
	if an.PipelineRecipe != "flux2-klein-9b" || an.PipelineCompatibility != "verified" {
		t.Fatalf("wrong recipe/contract: %s %s", an.PipelineRecipe, an.PipelineCompatibility)
	}
}

func TestFlux2DevRequiresMistralSmall24B(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "flux-2-dev-Q6_K.gguf"), "FLUX.2-dev", "flux2", 0)
	fakeGGUF(t, filepath.Join(root, "Mistral-Small-3.2-24B-Instruct-2506-Q5_K_M.gguf"), "Mistral-Small-3.2-24B-Instruct-2506", "mistral", 32)
	fakeSafetensors(t, filepath.Join(root, "flux2_ae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.PipelineRecipe != "flux2-dev" {
		t.Fatalf("FLUX.2-dev recipe invalid: %+v", an)
	}
}

func TestFlux3KleinRequiresQwen3VL4B(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "flux-3-image-klein-Q6_K.gguf"), "FLUX.3 Image Klein", "flux3", 0)
	fakeGGUF(t, filepath.Join(root, "Qwen3-VL-4B-Instruct-Q4_K_M.gguf"), "Qwen3-VL-4B-Instruct", "qwen3vl", 32)
	fakeSafetensors(t, filepath.Join(root, "flux2_ae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.PipelineRecipe != "flux3-klein" {
		t.Fatalf("FLUX.3 recipe invalid: %+v", an)
	}
}

func TestQwenImage21DedicatedVAEAndVL8B(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "qwen-image-2.1-Q4_K.gguf"), "Qwen-Image-2.1", "qwen-image", 0)
	fakeGGUF(t, filepath.Join(root, "Qwen3VL-8B-Instruct-Q4_K_M.gguf"), "Qwen3-VL-8B-Instruct", "qwen3vl", 32)
	fakeSafetensors(t, filepath.Join(root, "qwen_image_2.1_vae_bf16.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.PipelineRecipe != "qwen-image-2.1" {
		t.Fatalf("Qwen Image 2.1 invalid: %+v", an)
	}
}

func TestQwenImage21RejectsOldVAE(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "qwen-image-2.1-Q4_K.gguf"), "Qwen-Image-2.1", "qwen-image", 0)
	fakeGGUF(t, filepath.Join(root, "Qwen3VL-8B-Instruct-Q4_K_M.gguf"), "Qwen3-VL-8B-Instruct", "qwen3vl", 32)
	fakeSafetensors(t, filepath.Join(root, "qwen_image_vae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid {
		t.Fatalf("old Qwen Image VAE must not satisfy Qwen Image 2.1: %+v", an)
	}
}

func TestZImageRequiresQwen3_4BAndFlux1VAE(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "z-image-turbo-Q6_K.gguf"), "Z-Image-Turbo", "z-image", 0)
	fakeGGUF(t, filepath.Join(root, "Qwen3-4B-Instruct-2507-Q5_K_M.gguf"), "Qwen3-4B-Instruct-2507", "qwen3", 32)
	fakeSafetensors(t, filepath.Join(root, "ae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.PipelineRecipe != "z-image-turbo" {
		t.Fatalf("Z-Image Turbo invalid: %+v", an)
	}
}

func TestZImageTurboRejectsWrongEncoderRevision(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "z-image-turbo-Q4_K_M.gguf"), "Z-Image-Turbo", "z-image", 0)
	fakeGGUF(t, filepath.Join(root, "Qwen3-4B-Q4_K_M.gguf"), "Qwen3-4B", "qwen3", 32)
	fakeSafetensors(t, filepath.Join(root, "ae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || an.PipelineRecipe != "z-image-turbo" {
		t.Fatalf("Z-Image Turbo must require Qwen3-4B-Instruct-2507: valid=%v recipe=%s findings=%+v", an.Valid, an.PipelineRecipe, an.Findings)
	}
}

func TestZImageTurboRejectsFlux2VAE(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "z-image-turbo-Q4_K_M.gguf"), "Z-Image-Turbo", "z-image", 0)
	fakeGGUF(t, filepath.Join(root, "Qwen3-4B-Instruct-2507-Q4_K_M.gguf"), "Qwen3-4B-Instruct-2507", "qwen3", 32)
	fakeSafetensors(t, filepath.Join(root, "flux2-vae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid {
		t.Fatalf("Z-Image Turbo with FLUX.2 VAE must be rejected: %+v", an)
	}
}

func TestZImageTurboExecutorDefaults(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "z-image-turbo-Q4_K_M.gguf"), "Z-Image-Turbo", "z-image", 0)
	fakeGGUF(t, filepath.Join(root, "Qwen3-4B-Instruct-2507-Q4_K_M.gguf"), "Qwen3-4B-Instruct-2507", "qwen3", 32)
	fakeSafetensors(t, filepath.Join(root, "ae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid {
		t.Fatalf("Z-Image Turbo invalid: %+v", an.Findings)
	}
	caps := pipelineExecutorCapabilities(an)
	if len(caps) != 1 || caps[0].Request["steps"] != "8" || caps[0].Request["cfg_scale"] != "1.0" || caps[0].Request["sampling_method"] != "euler" {
		t.Fatalf("Z-Image Turbo executor defaults lost: %+v", caps)
	}
}

func TestSD35SplitRecipe(t *testing.T) {
	root := t.TempDir()
	fakeSafetensors(t, filepath.Join(root, "sd3.5_large.safetensors"), "joint_blocks.0.x_block.attn.qkv.weight")
	fakeSafetensors(t, filepath.Join(root, "sd3_vae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	fakeSafetensors(t, filepath.Join(root, "clip_l.safetensors"), "text_model.encoder.layers.0.self_attn.q_proj.weight")
	fakeSafetensors(t, filepath.Join(root, "clip_g.safetensors"), "text_model.encoder.layers.0.self_attn.q_proj.weight")
	fakeSafetensors(t, filepath.Join(root, "t5xxl_fp16.safetensors"), "encoder.block.0.layer.0.SelfAttention.q.weight", "shared.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.PipelineRecipe != "sd3.5" {
		t.Fatalf("SD3.5 split recipe invalid: %+v", an)
	}
}

func TestWan22A14BRequiresHighAndLowNoise(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "Wan2.2-T2V-A14B-LowNoise-Q8_0.gguf"), "Wan2.2 T2V A14B LowNoise", "wan", 0)
	fakeGGUF(t, filepath.Join(root, "Wan2.2-T2V-A14B-HighNoise-Q8_0.gguf"), "Wan2.2 T2V A14B HighNoise", "wan", 0)
	fakeGGUF(t, filepath.Join(root, "umt5-xxl-encoder-Q8_0.gguf"), "UMT5-XXL Encoder", "t5", 32)
	fakeSafetensors(t, filepath.Join(root, "wan_2.1_vae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.PipelineRecipe != "wan2.2-t2v-a14b" {
		t.Fatalf("Wan2.2 A14B invalid: %+v", an)
	}
	if pipelineLogicalCount(an.Components, RoleDiffusionModel, "high-noise") != 1 || pipelineLogicalCount(an.Components, RoleDiffusionModel, "low-noise") != 1 {
		t.Fatalf("noise branches not retained: %+v", an.Components)
	}
}

func TestWan21I2VRequiresClipVision(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "wan2.1-i2v-14b-480p-Q8_0.gguf"), "Wan2.1 I2V 14B 480P", "wan", 0)
	fakeGGUF(t, filepath.Join(root, "umt5-xxl-encoder-Q8_0.gguf"), "UMT5-XXL Encoder", "t5", 32)
	fakeSafetensors(t, filepath.Join(root, "wan_2.1_vae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	fakeSafetensors(t, filepath.Join(root, "clip_vision", "clip_vision_h.safetensors"), "vision_model.encoder.layers.0.self_attn.q_proj.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.PipelineRecipe != "wan2.1-i2v" {
		t.Fatalf("Wan I2V invalid: %+v", an)
	}
}

func TestWan22S2VRequiresAudioEncoder(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "wan2.2_s2v-14B-Q8_0.gguf"), "Wan2.2 S2V 14B", "wan", 0)
	fakeGGUF(t, filepath.Join(root, "umt5-xxl-encoder-Q8_0.gguf"), "UMT5-XXL Encoder", "t5", 32)
	fakeSafetensors(t, filepath.Join(root, "wan_2.1_vae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	fakeSafetensors(t, filepath.Join(root, "audio_encoders", "wav2vec2_large_english_fp16.safetensors"), "feature_extractor.conv_layers.0.conv.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.PipelineRecipe != "wan2.2-s2v" {
		t.Fatalf("Wan S2V invalid: %+v", an)
	}
}

func TestQwenImageOriginalRecipe(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "qwen-image-Q8_0.gguf"), "Qwen-Image", "qwen-image", 0)
	fakeGGUF(t, filepath.Join(root, "Qwen2.5-VL-7B-Instruct-Q8_0.gguf"), "Qwen2.5-VL-7B-Instruct", "qwen2.5-vl", 32)
	fakeSafetensors(t, filepath.Join(root, "qwen_image_vae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.PipelineRecipe != "qwen-image" {
		t.Fatalf("Qwen Image recipe invalid: %+v", an)
	}
}

func TestSDXLSplitRecipe(t *testing.T) {
	root := t.TempDir()
	fakeSafetensors(t, filepath.Join(root, "sd_xl_base_1.0.safetensors"), "input_blocks.0.0.weight", "output_blocks.0.0.weight")
	fakeSafetensors(t, filepath.Join(root, "sdxl_vae-fp16-fix.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	fakeSafetensors(t, filepath.Join(root, "clip_l.safetensors"), "text_model.encoder.layers.0.self_attn.q_proj.weight")
	fakeSafetensors(t, filepath.Join(root, "clip_g.safetensors"), "text_model.encoder.layers.0.self_attn.q_proj.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.PipelineRecipe != "sdxl" {
		t.Fatalf("SDXL split recipe invalid: %+v", an)
	}
}

func TestWan22TI2V5BRequiresWan22VAE(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "wan2.2_ti2v_5B_Q8_0.gguf"), "Wan2.2 TI2V 5B", "wan", 0)
	fakeGGUF(t, filepath.Join(root, "umt5-xxl-encoder-Q8_0.gguf"), "UMT5-XXL Encoder", "t5", 32)
	fakeSafetensors(t, filepath.Join(root, "wan2.2_vae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.PipelineRecipe != "wan2.2-ti2v-5b" {
		t.Fatalf("Wan2.2 TI2V 5B invalid: %+v", an)
	}
}

func TestFlux2KleinCapabilityContract(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "flux-2-klein-4b-Q8_0.gguf"), "FLUX.2-klein-4B", "flux2", 0)
	fakeGGUF(t, filepath.Join(root, "Qwen3-4B-Q8_0.gguf"), "Qwen3-4B", "qwen3", 32)
	fakeSafetensors(t, filepath.Join(root, "flux2_ae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.PipelineCapabilityContract != "verified" {
		t.Fatalf("capability contract invalid: %+v", an)
	}
}

func TestQwenImage21GGUFEditRequiresVisionProjector(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "qwen-image-2.1-Q4_K.gguf"), "Qwen-Image-2.1", "qwen-image", 0)
	fakeGGUF(t, filepath.Join(root, "Qwen3VL-8B-Instruct-Q4_K_M.gguf"), "Qwen3-VL-8B-Instruct", "qwen3vl", 32)
	fakeSafetensors(t, filepath.Join(root, "qwen_image_2.1_vae_bf16.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid {
		t.Fatalf("txt2img package must stay valid without mmproj: %+v", an.Findings)
	}
	evals := evaluatePipelineCapabilities(an)
	status := map[string]pipelineCapabilityEval{}
	for _, ev := range evals {
		status[ev.Def.ID] = ev
	}
	if status["txt2img"].Status != "verified" {
		t.Fatalf("txt2img should be verified: %+v", status)
	}
	if status["image-edit"].Status != "unavailable" || !strings.Contains(strings.Join(status["image-edit"].Missing, ","), "vision-projector:llm-vision") {
		t.Fatalf("GGUF VL image edit must require mmproj: %+v", status["image-edit"])
	}

	root2 := t.TempDir()
	fakeGGUF(t, filepath.Join(root2, "qwen-image-2.1-Q4_K.gguf"), "Qwen-Image-2.1", "qwen-image", 0)
	fakeGGUF(t, filepath.Join(root2, "Qwen3VL-8B-Instruct-Q4_K_M.gguf"), "Qwen3-VL-8B-Instruct", "qwen3vl", 32)
	fakeGGUFWithType(t, filepath.Join(root2, "mmproj-Qwen3VL-8B-Instruct-F16.gguf"), "Qwen3VL-8B-Instruct vision projector", "clip", "mmproj", 0)
	fakeSafetensors(t, filepath.Join(root2, "qwen_image_2.1_vae_bf16.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an2, err := (&App{}).AnalyzeDeterministic(root2)
	if err != nil {
		t.Fatal(err)
	}
	if !an2.Valid {
		t.Fatalf("Qwen Image 2.1 with mmproj invalid: %+v", an2.Findings)
	}
	for _, ev := range evaluatePipelineCapabilities(an2) {
		if ev.Def.ID == "image-edit" && ev.Status != "verified" {
			t.Fatalf("image-edit must be verified with mmproj: %+v", ev)
		}
	}
}

func TestWan22TI2VCapabilityModes(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "wan2.2_ti2v_5B_Q8_0.gguf"), "Wan2.2 TI2V 5B", "wan", 0)
	fakeGGUF(t, filepath.Join(root, "umt5-xxl-encoder-Q8_0.gguf"), "UMT5-XXL Encoder", "t5", 32)
	fakeSafetensors(t, filepath.Join(root, "wan2.2_vae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid {
		t.Fatalf("TI2V invalid: %+v", an.Findings)
	}
	modes := map[string]pipelineCapabilityEval{}
	for _, ev := range evaluatePipelineCapabilities(an) {
		modes[ev.Def.ID] = ev
	}
	if modes["t2v"].Status != "verified" || modes["i2v"].Status != "verified" {
		t.Fatalf("TI2V must expose T2V and I2V: %+v", modes)
	}
	if modes["i2v"].Def.RuntimeMode != "vid_gen" {
		t.Fatalf("Wan must require vid_gen: %+v", modes["i2v"])
	}
}

func TestFlux2ExecutorBindingContract(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "flux-2-klein-4b-Q8_0.gguf"), "FLUX.2-klein-4B", "flux2", 0)
	fakeGGUF(t, filepath.Join(root, "Qwen3-4B-Q8_0.gguf"), "Qwen3-4B", "qwen3", 32)
	fakeSafetensors(t, filepath.Join(root, "flux2_ae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.PipelineExecutorContract != "verified" {
		t.Fatalf("executor contract invalid: %+v", an)
	}
}

func TestWan22A14BExecutorBindsLowAndHighNoise(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "Wan2.2-T2V-A14B-LowNoise-Q8_0.gguf"), "Wan2.2 T2V A14B LowNoise", "wan", 0)
	fakeGGUF(t, filepath.Join(root, "Wan2.2-T2V-A14B-HighNoise-Q8_0.gguf"), "Wan2.2 T2V A14B HighNoise", "wan", 0)
	fakeGGUF(t, filepath.Join(root, "umt5-xxl-encoder-Q8_0.gguf"), "UMT5-XXL Encoder", "t5", 32)
	fakeSafetensors(t, filepath.Join(root, "wan_2.1_vae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.PipelineRecipe != "wan2.2-t2v-a14b" || an.PipelineExecutorContract != "verified" {
		t.Fatalf("Wan A14B invalid: %+v", an)
	}
}

func TestQwenImage21ExecutorEditRequiresLLMVisionOnlyForEdit(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "qwen-image-2.1-Q4_K.gguf"), "Qwen-Image-2.1", "qwen-image", 0)
	fakeGGUF(t, filepath.Join(root, "Qwen3VL-8B-Instruct-Q4_K_M.gguf"), "Qwen3-VL-8B-Instruct", "qwen3vl", 32)
	fakeGGUFWithType(t, filepath.Join(root, "mmproj-Qwen3VL-8B-Instruct-F16.gguf"), "Qwen3VL-8B-Instruct vision projector", "clip", "mmproj", 0)
	fakeSafetensors(t, filepath.Join(root, "qwen_image_2.1_vae_bf16.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid {
		t.Fatalf("Qwen Image 2.1 invalid: %+v", an.Findings)
	}
	caps := pipelineExecutorCapabilities(an)
	got := map[string]pipelineExecutorCapability{}
	for _, c := range caps {
		got[c.ID] = c
	}
	if strings.Contains(strings.Join(got["txt2img"].RequiredSlots, ","), "llm_vision") {
		t.Fatalf("txt2img must not require llm_vision: %+v", got["txt2img"])
	}
	if !strings.Contains(strings.Join(got["image-edit"].RequiredSlots, ","), "llm_vision") {
		t.Fatalf("image-edit must require llm_vision: %+v", got["image-edit"])
	}
	if got["image-edit"].Mode != "img_gen" || got["image-edit"].API != "generate_image" {
		t.Fatalf("wrong edit executor mapping: %+v", got["image-edit"])
	}
}

func TestQwenImage21DifferentCommunityVariantDoesNotHardFail(t *testing.T) {
	root := t.TempDir()
	fakeGGUF(t, filepath.Join(root, "qwen_image_2.1_Q6_K_XL.gguf"), "Qwen-Image-2.1", "qwen-image", 0)
	fakeGGUF(t, filepath.Join(root, "qwen3vl_8b_heretic-Q6_K.gguf"), "Qwen3VL-8B-Heretic", "qwen3vl", 32)
	fakeGGUFWithType(t, filepath.Join(root, "mmproj-qwen3vl_8b_customvision-f16.gguf"), "Qwen3VL-8B-CustomVision projector", "clip", "mmproj", 0)
	fakeSafetensors(t, filepath.Join(root, "qwen_image_2.1_vae_bf16.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")

	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid {
		t.Fatalf("weak community-variant naming mismatch must not hard-fail an otherwise compatible Qwen3-VL 8B pair: %+v", an.Findings)
	}
	if an.PipelineCompatibility != "partial" {
		t.Fatalf("unproven custom variant pair should be partial, got %s", an.PipelineCompatibility)
	}
}

func TestIdeogram4GGUFFamilyContract(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"diffusion/cond", "diffusion/uncond", "text_encoder", "vae", "lora"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fakeGGUF(t, filepath.Join(root, "diffusion", "cond", "ideogram4-Q6_K.gguf"), "Ideogram 4 conditional", "ideogram4", 0)
	fakeGGUF(t, filepath.Join(root, "diffusion", "uncond", "ideogram4_unconditional-Q5_K.gguf"), "Ideogram 4 unconditional", "ideogram4", 0)
	fakeGGUF(t, filepath.Join(root, "text_encoder", "Qwen3-VL-8B-Q4_K_M.gguf"), "Qwen3-VL-8B-Instruct", "qwen3vl", 32)
	fakeSafetensors(t, filepath.Join(root, "vae", "flux2-vae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")

	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.PipelineRecipe != "ideogram4" || an.Family != "ideogram4" || an.Runtime != "stable-diffusion.cpp" {
		t.Fatalf("Ideogram4 family contract invalid: %+v / %+v", an, an.Findings)
	}
	if pipelineLogicalCount(an.Components, RoleDiffusionModel, "main") != 1 ||
		pipelineLogicalCount(an.Components, RoleDiffusionModel, "uncond") != 1 ||
		pipelineLogicalCount(an.Components, RoleTextEncoder, "qwen3-vl-8b") != 1 ||
		pipelineLogicalCount(an.Components, RoleVAE, "flux2-vae") != 1 {
		t.Fatalf("Ideogram4 role graph incomplete: %+v", an.Components)
	}
}

func TestIdeogram4MissingUncondRejected(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"diffusion/cond", "diffusion/uncond", "text_encoder", "vae", "lora"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fakeGGUF(t, filepath.Join(root, "diffusion", "cond", "ideogram4-Q6_K.gguf"), "Ideogram 4 conditional", "ideogram4", 0)
	fakeGGUF(t, filepath.Join(root, "text_encoder", "Qwen3-VL-8B-Q4_K_M.gguf"), "Qwen3-VL-8B-Instruct", "qwen3vl", 32)
	fakeSafetensors(t, filepath.Join(root, "vae", "flux2-vae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid {
		t.Fatalf("Ideogram4 without unconditional branch must be rejected: %+v", an)
	}
	found := false
	for _, f := range an.Findings {
		if f.Code == "PIPELINE_REQUIRED_COMPONENT" && strings.Contains(f.Message, "uncond") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing uncond finding absent: %+v", an.Findings)
	}
}

func TestIdeogram4PrefersBalancedCommunityVariants(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"diffusion/cond", "diffusion/uncond", "text_encoder", "vae", "lora"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"ideogram4-Q8_0.gguf", "ideogram4-Q6_K.gguf", "ideogram4_Q5_K.gguf"} {
		fakeGGUF(t, filepath.Join(root, "diffusion", "cond", name), "Ideogram 4 conditional", "ideogram4", 0)
	}
	for _, name := range []string{"ideogram4_unconditional-Q8_0.gguf", "ideogram4_unconditional-Q5_K.gguf", "ideogram4_unconditional-Q4_K.gguf"} {
		fakeGGUF(t, filepath.Join(root, "diffusion", "uncond", name), "Ideogram 4 unconditional", "ideogram4", 0)
	}
	for _, name := range []string{"Qwen3-VL-8B-Heretic-Q8_0.gguf", "Qwen3-VL-8B-Heretic-Q5_K_M.gguf", "Qwen3-VL-8B-Heretic-Q4_K_M.gguf"} {
		fakeGGUF(t, filepath.Join(root, "text_encoder", name), "Qwen3-VL-8B-Heretic", "qwen3vl", 32)
	}
	fakeSafetensors(t, filepath.Join(root, "vae", "flux2-hdr-vae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	fakeSafetensors(t, filepath.Join(root, "vae", "flux2-vae.safetensors"), "encoder.conv_in.weight", "decoder.conv_out.weight")
	fakeSafetensors(t, filepath.Join(root, "lora", "realism_engine_v3.safetensors"), "lora_unet_down_blocks.0.weight")

	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.PipelineRecipe != "ideogram4" {
		t.Fatalf("Ideogram4 alternatives invalid: %+v / %+v", an, an.Findings)
	}
	selected := map[string]bool{}
	for _, c := range an.Components {
		if c.Selected {
			selected[c.Name] = true
		}
	}
	if !selected["ideogram4-Q6_K.gguf"] || !selected["ideogram4_unconditional-Q5_K.gguf"] || !selected["Qwen3-VL-8B-Heretic-Q5_K_M.gguf"] || !selected["flux2-vae.safetensors"] {
		t.Fatalf("unexpected Ideogram4 MAX selection: %+v", selected)
	}
	if selected["realism_engine_v3.safetensors"] || !selected["flux2-hdr-vae.safetensors"] {
		t.Fatalf("LoRA must stay excluded while HDR VAE must be retained as the fifth MAX component: %+v", selected)
	}
}

func TestPyTorchExtensionDoesNotForcePyTorchRuntimeInsideImagePipeline(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "diffusion"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, "diffusion", "ideogram4-Q5_0.pt")
	fakeTorch(t, p)
	c, _, err := (&App{}).inspectComponent(p, "diffusion/ideogram4-Q5_0.pt")
	if err != nil {
		t.Fatal(err)
	}
	if c.Runtime != "stable-diffusion.cpp" || c.Role != RoleDiffusionModel || c.Format != "pytorch" {
		t.Fatalf(".pt inside a proven image pipeline must keep its file format but bind to stable-diffusion.cpp: %+v", c)
	}
}

func TestScanFilesTraversesDotAndUnderscoreUserFolders(t *testing.T) {
	root := t.TempDir()
	paths := []string{
		".adapters/consistency/hidden-task.safetensors",
		"_adapters/restore/private-task.safetensors",
		"regular/outpaint/normal-task.safetensors",
	}
	for _, rel := range paths {
		fakeSafetensors(t, filepath.Join(root, filepath.FromSlash(rel)),
			"transformer.block.0.proj.lora_A.weight",
			"transformer.block.0.proj.lora_B.weight")
	}
	files, err := scanFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, p := range files {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			t.Fatal(err)
		}
		got[filepath.ToSlash(rel)] = true
	}
	for _, rel := range paths {
		if !got[rel] {
			t.Fatalf("recursive scan skipped nested user folder: %s; got=%v", rel, got)
		}
	}
}
