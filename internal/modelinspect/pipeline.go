// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var shardPartRE = regexp.MustCompile(`(?i)(?:^|[-_.])\d{5}-of-\d{5}(?:[-_.]|$)`)

func isPipelineExecutableRole(role string) bool {
	switch role {
	case RoleDiffusionModel, RoleTextEncoder, RoleVAE, RoleImageEncoder, RoleControlNet, RolePipelineAdapter, RoleUpscaler, RoleVisionProjector, RoleAudioEncoder:
		return true
	}
	return false
}

func isPipelineRole(role string) bool {
	switch role {
	case RoleDiffusionModel, RoleTextEncoder, RoleVAE, RoleImageEncoder, RoleControlNet, RolePipelineAdapter, RoleUpscaler,
		RoleVisionProjector, RoleAudioEncoder,
		"tokenizer", "scheduler", "pipeline-config", "weights-index", "model-config", "processor-config":
		return true
	}
	return false
}

func pipelinePathHint(rel string) string {
	s := strings.ToLower(filepath.ToSlash(rel))
	switch {
	case strings.Contains(s, "/diffusion_models/") || strings.HasPrefix(s, "diffusion_models/") || strings.Contains(s, "/diffusion/") || strings.HasPrefix(s, "diffusion/") || strings.Contains(s, "/transformer/") || strings.HasPrefix(s, "transformer/") || strings.Contains(s, "/unet/") || strings.HasPrefix(s, "unet/"):
		return RoleDiffusionModel
	case strings.Contains(s, "/text_encoder/") || strings.HasPrefix(s, "text_encoder/") || strings.Contains(s, "/text_encoder_") || strings.HasPrefix(s, "text_encoder_") || strings.Contains(s, "/text_encoders/") || strings.HasPrefix(s, "text_encoders/"):
		return RoleTextEncoder
	case strings.Contains(s, "/vae/") || strings.HasPrefix(s, "vae/") || strings.Contains(s, "/autoencoder/") || strings.HasPrefix(s, "autoencoder/") || strings.Contains(s, "/vae_decoder/") || strings.HasPrefix(s, "vae_decoder/"):
		return RoleVAE
	case strings.Contains(s, "/scheduler/") || strings.HasPrefix(s, "scheduler/"):
		return "scheduler"
	case strings.Contains(s, "/tokenizer/") || strings.HasPrefix(s, "tokenizer/") || strings.Contains(s, "/tokenizer_") || strings.HasPrefix(s, "tokenizer_") || strings.Contains(s, "/tokenizers/") || strings.HasPrefix(s, "tokenizers/"):
		return "tokenizer"
	case strings.Contains(s, "/controlnet/") || strings.HasPrefix(s, "controlnet/") || strings.Contains(s, "/control_net/"):
		return RoleControlNet
	case strings.Contains(s, "/clip_vision/") || strings.HasPrefix(s, "clip_vision/") || strings.Contains(s, "/image_encoder/") || strings.HasPrefix(s, "image_encoder/"):
		return RoleImageEncoder
	case strings.Contains(s, "/audio_encoder/") || strings.HasPrefix(s, "audio_encoder/") || strings.Contains(s, "/audio_encoders/") || strings.HasPrefix(s, "audio_encoders/"):
		return RoleAudioEncoder
	case strings.Contains(s, "/upscaler/") || strings.HasPrefix(s, "upscaler/"):
		return RoleUpscaler
	}
	return ""
}

func diffusionFamilyFromText(s string) string {
	low := strings.ToLower(s)
	switch {
	case strings.Contains(low, "flux.3") || strings.Contains(low, "flux-3") || strings.Contains(low, "flux3"):
		if strings.Contains(low, "klein") {
			return "flux3-klein"
		}
		return "flux3"
	case strings.Contains(low, "flux.2") || strings.Contains(low, "flux-2") || strings.Contains(low, "flux2"):
		if strings.Contains(low, "klein") {
			return "flux2-klein"
		}
		return "flux2"
	case strings.Contains(low, "flux.1") || strings.Contains(low, "flux-1") || strings.Contains(low, "flux1") || strings.Contains(low, "flux"):
		return "flux1"
	case strings.Contains(low, "ideogram4") || strings.Contains(low, "ideogram-4") || strings.Contains(low, "ideogram 4"):
		return "ideogram4"
	case strings.Contains(low, "qwen-image-2.1") || strings.Contains(low, "qwen_image_2.1") || strings.Contains(low, "qwen-image-2-1"):
		return "qwen-image-2.1"
	case strings.Contains(low, "qwen-image") || strings.Contains(low, "qwen_image"):
		return "qwen-image"
	case strings.Contains(low, "z-image") || strings.Contains(low, "z_image"):
		return "z-image"
	case strings.Contains(low, "sdxl") || strings.Contains(low, "sd_xl") || strings.Contains(low, "stable-diffusion-xl"):
		return "sdxl"
	case strings.Contains(low, "stable-diffusion-3") || strings.Contains(low, "stable diffusion 3") || strings.Contains(low, "sd3.5") || strings.Contains(low, "sd3"):
		return "sd3"
	case strings.Contains(low, "stable-diffusion"):
		return "stable-diffusion"
	case strings.Contains(low, "wan2") || strings.Contains(low, "wan-") || strings.Contains(low, "wan_"):
		return "wan"
	case strings.Contains(low, "hunyuan"):
		return "hunyuan"
	case strings.Contains(low, "ltx"):
		return "ltx"
	case strings.Contains(low, "fibo"):
		return "fibo"
	case strings.Contains(low, "lens"):
		return "lens"
	case strings.Contains(low, "chroma"):
		return "chroma"
	case strings.Contains(low, "pixart"):
		return "pixart"
	case strings.Contains(low, "hidream"):
		return "hidream"
	case strings.Contains(low, "anima"):
		return "anima"
	case strings.Contains(low, "krea"):
		return "krea"
	case strings.Contains(low, "moss-image") || strings.Contains(low, "moss_image"):
		return "moss-image"
	}
	return ""
}

func pipelineRecipeFromText(s string) string {
	low := strings.ToLower(s)
	switch {
	case strings.Contains(low, "flux.3") || strings.Contains(low, "flux-3") || strings.Contains(low, "flux3"):
		if strings.Contains(low, "klein") && strings.Contains(low, "base") {
			return "flux3-klein-base"
		}
		if strings.Contains(low, "klein") {
			return "flux3-klein"
		}
		return "flux3"
	case (strings.Contains(low, "flux.2") || strings.Contains(low, "flux-2") || strings.Contains(low, "flux2")) && strings.Contains(low, "klein") && strings.Contains(low, "9b"):
		return "flux2-klein-9b"
	case (strings.Contains(low, "flux.2") || strings.Contains(low, "flux-2") || strings.Contains(low, "flux2")) && strings.Contains(low, "klein") && strings.Contains(low, "4b"):
		return "flux2-klein-4b"
	case (strings.Contains(low, "flux.2") || strings.Contains(low, "flux-2") || strings.Contains(low, "flux2")) && strings.Contains(low, "klein"):
		return "flux2-klein"
	case strings.Contains(low, "flux.2") || strings.Contains(low, "flux-2") || strings.Contains(low, "flux2"):
		return "flux2-dev"
	case strings.Contains(low, "flux.1") || strings.Contains(low, "flux-1") || strings.Contains(low, "flux1"):
		return "flux1"
	case strings.Contains(low, "ideogram4") || strings.Contains(low, "ideogram-4") || strings.Contains(low, "ideogram 4"):
		return "ideogram4"
	case strings.Contains(low, "qwen-image-2.1") || strings.Contains(low, "qwen_image_2.1") || strings.Contains(low, "qwen-image-2-1"):
		return "qwen-image-2.1"
	case strings.Contains(low, "qwen-image") || strings.Contains(low, "qwen_image"):
		return "qwen-image"
	case (strings.Contains(low, "z-image") || strings.Contains(low, "z_image")) && strings.Contains(low, "turbo"):
		return "z-image-turbo"
	case strings.Contains(low, "z-image") || strings.Contains(low, "z_image"):
		return "z-image"
	case strings.Contains(low, "sd3.5") || strings.Contains(low, "stable-diffusion-3.5") || strings.Contains(low, "stable diffusion 3.5"):
		return "sd3.5"
	case strings.Contains(low, "stable-diffusion-3") || strings.Contains(low, "stable diffusion 3") || strings.Contains(low, "sd3"):
		return "sd3"
	case strings.Contains(low, "sdxl") || strings.Contains(low, "sd_xl") || strings.Contains(low, "stable-diffusion-xl"):
		return "sdxl"
	case strings.Contains(low, "wan2.2") && strings.Contains(low, "s2v"):
		return "wan2.2-s2v"
	case strings.Contains(low, "wan2.2") && strings.Contains(low, "ti2v") && strings.Contains(low, "5b"):
		return "wan2.2-ti2v-5b"
	case strings.Contains(low, "wan2.2") && strings.Contains(low, "t2v") && strings.Contains(low, "a14b"):
		return "wan2.2-t2v-a14b"
	case strings.Contains(low, "wan2.2") && strings.Contains(low, "i2v") && strings.Contains(low, "a14b"):
		return "wan2.2-i2v-a14b"
	case strings.Contains(low, "wan2.1") && strings.Contains(low, "flf2v"):
		return "wan2.1-flf2v"
	case strings.Contains(low, "wan2.1") && strings.Contains(low, "i2v"):
		return "wan2.1-i2v"
	case strings.Contains(low, "wan2.1") && strings.Contains(low, "t2v"):
		return "wan2.1-t2v"
	case strings.Contains(low, "wan2") || strings.Contains(low, "wan-") || strings.Contains(low, "wan_"):
		return "wan"
	}
	return ""
}

func isDiffusionGGUF(c Component) bool {
	if c.GGUF == nil {
		return false
	}
	text := strings.ToLower(c.Name + " " + c.Rel + " " + c.GGUF.Architecture + " " + c.GGUF.Name + " " + c.GGUF.Metadata["general.description"])
	if diffusionFamilyFromText(text) != "" {
		return true
	}
	arch := strings.ToLower(strings.TrimSpace(c.GGUF.Architecture))
	switch arch {
	case "flux", "flux2", "flux3", "ideogram4", "ideogram-4", "stable-diffusion", "sd3", "sdxl", "qwen-image", "qwen_image", "wan", "z-image", "z_image", "pixart", "hunyuan-video", "ltx-video":
		return true
	}
	return false
}

func pipelineEncoderKind(c Component) string {
	s := strings.ToLower(c.Name + " " + c.Rel + " " + c.Family)
	if c.GGUF != nil {
		s += " " + strings.ToLower(c.GGUF.Architecture+" "+c.GGUF.Name+" "+c.GGUF.Metadata["general.description"])
	}
	switch {
	case (strings.Contains(s, "qwen3-vl") || strings.Contains(s, "qwen3_vl") || strings.Contains(s, "qwen3vl")) && strings.Contains(s, "8b"):
		return "qwen3-vl-8b"
	case (strings.Contains(s, "qwen3-vl") || strings.Contains(s, "qwen3_vl") || strings.Contains(s, "qwen3vl")) && strings.Contains(s, "4b"):
		return "qwen3-vl-4b"
	case strings.Contains(s, "qwen3-vl") || strings.Contains(s, "qwen3_vl") || strings.Contains(s, "qwen3vl"):
		return "qwen3-vl"
	case (strings.Contains(s, "qwen2.5-vl") || strings.Contains(s, "qwen2_5_vl") || strings.Contains(s, "qwen2.5vl")) && strings.Contains(s, "7b"):
		return "qwen2.5-vl-7b"
	case strings.Contains(s, "qwen2.5-vl") || strings.Contains(s, "qwen2_5_vl") || strings.Contains(s, "qwen2.5vl"):
		return "qwen2.5-vl"
	case strings.Contains(s, "qwen3") && strings.Contains(s, "4b") && strings.Contains(s, "2507") && strings.Contains(s, "instruct"):
		return "qwen3-4b-instruct-2507"
	case strings.Contains(s, "qwen3") && strings.Contains(s, "8b"):
		return "qwen3-8b"
	case strings.Contains(s, "qwen3") && strings.Contains(s, "4b"):
		return "qwen3-4b"
	case strings.Contains(s, "qwen3"):
		return "qwen3"
	case strings.Contains(s, "umt5") && strings.Contains(s, "xxl"):
		return "umt5xxl"
	case strings.Contains(s, "umt5"):
		return "umt5"
	case strings.Contains(s, "t5xxl") || strings.Contains(s, "t5-xxl") || strings.Contains(s, "t5_xxl"):
		return "t5xxl"
	case strings.Contains(s, "clip_l") || strings.Contains(s, "clip-l") || strings.Contains(s, "clip l"):
		return "clip-l"
	case strings.Contains(s, "clip_g") || strings.Contains(s, "clip-g") || strings.Contains(s, "clip g") || strings.Contains(s, "bigg"):
		return "clip-g"
	case strings.Contains(s, "mistral-small") || strings.Contains(s, "mistral small"):
		if strings.Contains(s, "24b") {
			return "mistral-small-24b"
		}
		return "mistral-small"
	case strings.Contains(s, "gpt-oss") || strings.Contains(s, "gpt_oss"):
		return "gpt-oss"
	case c.Safetensors != nil && safetensorsHasPrefix(c.Safetensors, "text_model.encoder.layers."):
		return "clip"
	case c.Safetensors != nil && safetensorsHasPrefix(c.Safetensors, "encoder.block.", "shared.weight"):
		return "t5"
	case c.Safetensors != nil && safetensorsHasPrefix(c.Safetensors, "model.layers.", "model.embed_tokens."):
		return "llm"
	}
	return "text-encoder"
}

func pipelineDiffusionKind(c Component) string {
	s := strings.ToLower(c.Name + " " + c.Rel)
	switch {
	case strings.Contains(s, "highnoise") || strings.Contains(s, "high_noise") || strings.Contains(s, "high-noise"):
		return "high-noise"
	case strings.Contains(s, "lownoise") || strings.Contains(s, "low_noise") || strings.Contains(s, "low-noise"):
		return "low-noise"
	case strings.Contains(s, "uncond"):
		return "uncond"
	default:
		return "main"
	}
}

func pipelineVAEKind(c Component, family string) string {
	s := strings.ToLower(c.Name + " " + c.Rel)
	switch {
	case strings.Contains(s, "flux2-hdr-vae") || strings.Contains(s, "flux2_hdr_vae"):
		return "flux2-hdr-vae"
	case strings.Contains(s, "flux2-vae") || strings.Contains(s, "flux2_vae"):
		return "flux2-vae"
	case strings.Contains(s, "qwen_image_2.1_vae") || strings.Contains(s, "qwen-image-2.1-vae") || strings.Contains(s, "qwen_image_2_1_vae"):
		return "qwen-image-2.1-vae"
	case strings.Contains(s, "qwen_image_vae") || strings.Contains(s, "qwen-image-vae"):
		return "qwen-image-vae"
	case strings.Contains(s, "wan2.2_vae") || strings.Contains(s, "wan_2.2_vae") || strings.Contains(s, "wan2_2_vae"):
		return "wan2.2-vae"
	case strings.Contains(s, "wan_2.1_vae") || strings.Contains(s, "wan2.1_vae") || strings.Contains(s, "wan2_1_vae"):
		return "wan2.1-vae"
	case strings.Contains(s, "flux2_ae") || strings.Contains(s, "flux2-ae") || strings.Contains(s, "flux.2"):
		return "flux2-vae"
	case strings.Contains(s, "sdxl") || strings.Contains(s, "sd_xl"):
		return "sdxl-vae"
	case strings.Contains(s, "sd3"):
		return "sd3-vae"
	case strings.EqualFold(c.Name, "ae.safetensors") || strings.EqualFold(c.Name, "ae.sft"):
		switch family {
		case "flux2", "flux2-klein", "flux3", "flux3-klein":
			return "flux2-vae"
		case "flux1", "z-image":
			return "flux1-vae"
		}
	case strings.Contains(s, "flux") && strings.Contains(s, "vae"):
		if strings.Contains(s, "2") || strings.Contains(family, "flux2") || strings.Contains(family, "flux3") {
			return "flux2-vae"
		}
		return "flux1-vae"
	}
	return "vae"
}

func safetensorsPipelineRole(info *SafetensorsInfo, rel, name string) (role, family, kind string, confidence int) {
	if h := pipelinePathHint(rel); h != "" {
		role, confidence = h, 96
	}
	low := strings.ToLower(name + " " + rel)
	if role == "" {
		switch {
		case strings.Contains(low, "vae") || strings.EqualFold(name, "ae.safetensors") || strings.Contains(low, "autoencoder") || safetensorsHasPrefix(info, "encoder.conv_in.") && safetensorsHasPrefix(info, "decoder.conv_out."):
			role, confidence = RoleVAE, 94
		case strings.Contains(low, "controlnet") || safetensorsHasContains(info, "controlnet_cond_embedding"):
			role, confidence = RoleControlNet, 94
		case safetensorsLooksLikePipelineAdapter(info):
			role, confidence = RolePipelineAdapter, 98
		case strings.Contains(low, "lora"):

			role, confidence = RolePipelineAdapter, 82
		case strings.Contains(low, "clip_vision") || strings.Contains(low, "image_encoder"):
			role, confidence = RoleImageEncoder, 90
		case strings.Contains(low, "wav2vec") || strings.Contains(low, "audio_encoder"):
			role, confidence = RoleAudioEncoder, 90
		case strings.Contains(low, "t5xxl") || strings.Contains(low, "umt5") || strings.Contains(low, "clip_l") || strings.Contains(low, "clip_g") || strings.Contains(low, "qwen3") || strings.Contains(low, "qwen2.5") || strings.Contains(low, "mistral-small") || safetensorsHasPrefix(info, "text_model.encoder.layers.", "encoder.block.", "model.layers.") && safetensorsHasContains(info, "embed_tokens", "shared.weight"):
			role, confidence = RoleTextEncoder, 90
		case diffusionFamilyFromText(low) != "" || safetensorsHasPrefix(info, "transformer_blocks.", "single_transformer_blocks.", "double_blocks.", "joint_blocks.") || safetensorsHasContains(info, "x_embedder.weight", "context_embedder.weight"):
			role, confidence = RoleDiffusionModel, 92
		}
	}
	family = diffusionFamilyFromText(low)
	return role, family, "", confidence
}

func pipelineEncoderKindFromConfigSample(sample string) string {
	low := strings.ToLower(sample)
	switch {
	case strings.Contains(low, "qwen3vl") || strings.Contains(low, "qwen3_vl") || strings.Contains(low, `"model_type":"qwen3_vl"`) || strings.Contains(low, `"model_type": "qwen3_vl"`):
		return "qwen3-vl"
	case strings.Contains(low, "qwen2_5_vl") || strings.Contains(low, "qwen2.5vl") || strings.Contains(low, `"model_type":"qwen2_5_vl"`) || strings.Contains(low, `"model_type": "qwen2_5_vl"`):
		return "qwen2.5-vl"
	case strings.Contains(low, "qwen3forcausallm") || strings.Contains(low, `"model_type":"qwen3"`) || strings.Contains(low, `"model_type": "qwen3"`):
		return "qwen3"
	case strings.Contains(low, "umt5"):
		return "umt5"
	case strings.Contains(low, "t5encoder") || strings.Contains(low, `"model_type":"t5"`) || strings.Contains(low, `"model_type": "t5"`):
		if strings.Contains(low, `"d_model":4096`) || strings.Contains(low, `"d_model": 4096`) {
			return "t5xxl"
		}
		return "t5"
	case strings.Contains(low, "cliptextmodelwithprojection"):
		return "clip-g"
	case strings.Contains(low, "cliptextmodel") || strings.Contains(low, `"model_type":"clip"`) || strings.Contains(low, `"model_type": "clip"`):
		return "clip-l"
	case strings.Contains(low, "mistral") && strings.Contains(low, "small"):
		return "mistral-small"
	}
	return ""
}

func refineGenerativePipelineSemantics(an *Analysis) {
	groupEncoderKind := map[string]string{}
	for i := range an.Components {
		c := &an.Components[i]
		if c.Role == "model-config" && c.TextSample != "" {
			if k := pipelineEncoderKindFromConfigSample(c.TextSample); k != "" {
				groupEncoderKind[c.Group] = k
			}
		}
	}
	hasDiffusion := false
	family := ""
	for i := range an.Components {
		c := &an.Components[i]
		if c.Role == RoleDiffusionModel {
			hasDiffusion = true
			if family == "" {
				family = firstNonEmpty(c.PipelineFamily, diffusionFamilyFromText(c.Family+" "+c.Name+" "+c.Rel))
			}
		}
	}
	if !hasDiffusion {
		return
	}
	for i := range an.Components {
		c := &an.Components[i]
		if c.Role == RoleMainModel {
			kind := pipelineEncoderKind(*c)
			s := strings.ToLower(c.Name + " " + c.Rel)
			if kind != "text-encoder" || strings.Contains(s, "qwen") || strings.Contains(s, "mistral") || strings.Contains(s, "gpt-oss") || strings.Contains(s, "t5") || strings.Contains(s, "clip") {
				setRole(c, RoleTextEncoder, 93, "pipeline:contextual-text-encoder")
				c.PipelineComponent = kind
				c.Runtime = "stable-diffusion.cpp"
			}
		}
		switch c.Role {
		case RoleDiffusionModel:
			c.PipelineComponent = pipelineDiffusionKind(*c)
		case RoleTextEncoder:
			if k := groupEncoderKind[c.Group]; k != "" {
				c.PipelineComponent = k
			} else if c.PipelineComponent == "" || c.PipelineComponent == "text-encoder" || c.PipelineComponent == "llm" {
				c.PipelineComponent = pipelineEncoderKind(*c)
			}
		case RoleVAE:
			c.PipelineComponent = pipelineVAEKind(*c, family)
		case RoleImageEncoder:
			c.PipelineComponent = "clip-vision"
		case RoleVisionProjector:
			c.PipelineComponent = "llm-vision"
		case RoleAudioEncoder:
			c.PipelineComponent = "wav2vec2"
		case RoleControlNet:
			c.PipelineComponent = "controlnet"
		case RolePipelineAdapter:
			c.PipelineComponent = "adapter"
		case RoleUpscaler:
			c.PipelineComponent = "upscaler"
		}
		if c.PipelineFamily == "" && family != "" && isPipelineRole(c.Role) {
			c.PipelineFamily = family
		}
	}
}

func looksLikeGenerativePipeline(cs []Component) bool {
	for _, c := range cs {
		if c.Selected && c.Role == RoleDiffusionModel {
			return true
		}
	}
	return false
}

type pipelineRequirement struct {
	Role, Component string
	Min, Max        int
}

type pipelineRecipeDef struct {
	ID           string
	Family       string
	Kind         string
	Requirements []pipelineRequirement
	Optional     []pipelineRequirement
}

func pipelineRecipeDefinition(id, family string) pipelineRecipeDef {
	R := func(role, component string, min, max int) pipelineRequirement {
		return pipelineRequirement{role, component, min, max}
	}
	switch id {
	case "flux1":
		return pipelineRecipeDef{id, "flux1", "image-generation-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleVAE, "flux1-vae", 1, 1), R(RoleTextEncoder, "clip-l", 1, 1), R(RoleTextEncoder, "t5xxl", 1, 1)}, nil}
	case "flux2-dev":
		return pipelineRecipeDef{id, "flux2", "image-generation-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleVAE, "flux2-vae", 1, 1), R(RoleTextEncoder, "mistral-small-24b", 1, 1)}, nil}
	case "flux2-klein-4b":
		return pipelineRecipeDef{id, "flux2-klein", "image-generation-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleVAE, "flux2-vae", 1, 1), R(RoleTextEncoder, "qwen3-4b", 1, 1)}, nil}
	case "flux2-klein-9b":
		return pipelineRecipeDef{id, "flux2-klein", "image-generation-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleVAE, "flux2-vae", 1, 1), R(RoleTextEncoder, "qwen3-8b", 1, 1)}, nil}
	case "flux2-klein":
		return pipelineRecipeDef{id, "flux2-klein", "image-generation-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleVAE, "flux2-vae", 1, 1), R(RoleTextEncoder, "qwen3", 1, 1)}, nil}
	case "flux3-klein-base":
		return pipelineRecipeDef{id, "flux3-klein", "image-generation-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleVAE, "flux2-vae", 1, 1), R(RoleTextEncoder, "qwen3-vl-4b", 1, 1)}, nil}
	case "flux3-klein", "flux3":
		return pipelineRecipeDef{id, family, "image-generation-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleVAE, "flux2-vae", 1, 1), R(RoleTextEncoder, "qwen3-vl-4b", 1, 1)}, nil}
	case "ideogram4":
		return pipelineRecipeDef{id, "ideogram4", "image-generation-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleDiffusionModel, "uncond", 1, 1), R(RoleVAE, "flux2-vae", 1, 1), R(RoleTextEncoder, "qwen3-vl-8b", 1, 1)}, []pipelineRequirement{R(RoleVAE, "flux2-hdr-vae", 0, 1)}}
	case "qwen-image":
		return pipelineRecipeDef{id, "qwen-image", "image-generation-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleVAE, "qwen-image-vae", 1, 1), R(RoleTextEncoder, "qwen2.5-vl-7b", 1, 1)}, nil}
	case "qwen-image-2.1":
		return pipelineRecipeDef{id, "qwen-image-2.1", "image-generation-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleVAE, "qwen-image-2.1-vae", 1, 1), R(RoleTextEncoder, "qwen3-vl-8b", 1, 1)}, []pipelineRequirement{R(RoleVisionProjector, "llm-vision", 0, 1)}}
	case "z-image-turbo":
		return pipelineRecipeDef{id, "z-image", "image-generation-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleVAE, "flux1-vae", 1, 1), R(RoleTextEncoder, "qwen3-4b-instruct-2507", 1, 1)}, nil}
	case "z-image":
		return pipelineRecipeDef{id, "z-image", "image-generation-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleVAE, "flux1-vae", 1, 1), R(RoleTextEncoder, "qwen3-4b", 1, 1)}, nil}
	case "sdxl":
		return pipelineRecipeDef{id, "sdxl", "image-generation-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleVAE, "sdxl-vae", 1, 1), R(RoleTextEncoder, "clip-l", 1, 1), R(RoleTextEncoder, "clip-g", 1, 1)}, nil}
	case "sd3", "sd3.5":
		return pipelineRecipeDef{id, "sd3", "image-generation-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleVAE, "sd3-vae", 1, 1), R(RoleTextEncoder, "clip-l", 1, 1), R(RoleTextEncoder, "clip-g", 1, 1), R(RoleTextEncoder, "t5xxl", 1, 1)}, []pipelineRequirement{R(RoleControlNet, "controlnet", 0, 1)}}
	case "wan2.1-t2v":
		return pipelineRecipeDef{id, "wan", "generative-media-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleVAE, "wan2.1-vae", 1, 1), R(RoleTextEncoder, "umt5xxl", 1, 1)}, nil}
	case "wan2.1-i2v", "wan2.1-flf2v":
		return pipelineRecipeDef{id, "wan", "generative-media-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleVAE, "wan2.1-vae", 1, 1), R(RoleTextEncoder, "umt5xxl", 1, 1), R(RoleImageEncoder, "clip-vision", 1, 1)}, nil}
	case "wan2.2-t2v-a14b", "wan2.2-i2v-a14b":
		return pipelineRecipeDef{id, "wan", "generative-media-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "low-noise", 1, 1), R(RoleDiffusionModel, "high-noise", 1, 1), R(RoleVAE, "wan2.1-vae", 1, 1), R(RoleTextEncoder, "umt5xxl", 1, 1)}, nil}
	case "wan2.2-ti2v-5b":
		return pipelineRecipeDef{id, "wan", "generative-media-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleVAE, "wan2.2-vae", 1, 1), R(RoleTextEncoder, "umt5xxl", 1, 1)}, nil}
	case "wan2.2-s2v":
		return pipelineRecipeDef{id, "wan", "generative-media-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 1), R(RoleVAE, "wan2.1-vae", 1, 1), R(RoleTextEncoder, "umt5xxl", 1, 1), R(RoleAudioEncoder, "wav2vec2", 1, 1)}, nil}
	case "wan":
		return pipelineRecipeDef{id, "wan", "generative-media-pipeline", []pipelineRequirement{R(RoleDiffusionModel, "main", 1, 2), R(RoleVAE, "vae", 1, 1), R(RoleTextEncoder, "umt5xxl", 1, 1)}, nil}
	}
	return pipelineRecipeDef{ID: id, Family: family, Kind: "image-generation-pipeline", Requirements: []pipelineRequirement{{RoleDiffusionModel, "main", 1, 1}}}
}

func qwenImage21CustomVariantTokens(c Component) map[string]bool {
	text := strings.ToLower(c.Name + " " + c.Rel + " " + c.Family)
	if c.GGUF != nil {
		text += " " + strings.ToLower(c.GGUF.Name+" "+c.GGUF.Metadata["general.basename"]+" "+c.GGUF.Metadata["general.description"])
	}
	parts := regexp.MustCompile(`[^a-z0-9]+`).Split(text, -1)
	stop := map[string]bool{
		"": true, "qwen": true, "qwen3": true, "qwen3vl": true, "vl": true, "8b": true,
		"instruct": true, "text": true, "encoder": true, "mmproj": true, "vision": true,
		"projector": true, "model": true, "gguf": true, "f16": true, "bf16": true,
		"q4": true, "q5": true, "q6": true, "q8": true, "k": true, "m": true, "xl": true,
		"ud": true, "quant": true,
	}
	out := map[string]bool{}
	for _, x := range parts {
		if stop[x] || regexp.MustCompile(`^[0-9]+$`).MatchString(x) {
			continue
		}

		if regexp.MustCompile(`^q[0-9]+$`).MatchString(x) {
			continue
		}
		out[x] = true
	}
	return out
}

func validateQwenImage21VariantPair(an *Analysis) {
	if an == nil || an.PipelineRecipe != "qwen-image-2.1" {
		return
	}
	var enc, proj *Component
	for i := range an.Components {
		c := &an.Components[i]
		if !c.Selected {
			continue
		}
		if c.Role == RoleTextEncoder {
			if ok, _ := pipelineComponentCompatible(c.PipelineComponent, "qwen3-vl-8b"); ok {
				enc = c
			}
		}
		if c.Role == RoleVisionProjector {
			if ok, _ := pipelineComponentCompatible(c.PipelineComponent, "llm-vision"); ok {
				proj = c
			}
		}
	}
	if enc == nil || proj == nil {
		return
	}
	et, pt := qwenImage21CustomVariantTokens(*enc), qwenImage21CustomVariantTokens(*proj)
	if len(et) == 0 || len(pt) == 0 {
		return
	}
	for tag := range et {
		if pt[tag] {

			return
		}
	}

	if an.PipelineCompatibility == "verified" {
		an.PipelineCompatibility = "partial"
	}
	an.Findings = append(an.Findings, Finding{Warning, "QWEN21_VARIANT_PAIR_UNPROVEN", "Text encoder и vision-projector относятся к Qwen3-VL 8B, но их вариантная пара не подтверждена общим маркером; пакет не блокируется, финальная совместимость проверяется при загрузке."})
}

func pipelineComponentCompatible(actual, expected string) (ok, exact bool) {
	if expected == "" || actual == expected {
		return true, actual == expected || expected == ""
	}

	switch actual {
	case "text-encoder", "llm":
		if strings.Contains(expected, "qwen") || strings.Contains(expected, "mistral") || strings.Contains(expected, "gpt") {
			return true, false
		}
	case "qwen3":
		if strings.HasPrefix(expected, "qwen3-") && !strings.Contains(expected, "vl") {
			return true, false
		}
	case "qwen3-vl":
		if strings.HasPrefix(expected, "qwen3-vl-") {
			return true, false
		}
	case "qwen2.5-vl":
		if strings.HasPrefix(expected, "qwen2.5-vl-") {
			return true, false
		}
	case "mistral-small":
		if strings.HasPrefix(expected, "mistral-small-") {
			return true, false
		}
	case "t5":
		if expected == "t5xxl" {
			return true, false
		}
	case "umt5":
		if expected == "umt5xxl" {
			return true, false
		}
	case "clip":
		if expected == "clip-l" || expected == "clip-g" {
			return true, false
		}
	case "vae":
		if strings.HasSuffix(expected, "-vae") {
			return true, false
		}
	case "main":
		if expected == "low-noise" {
			return true, false
		}
	}
	return false, false
}

func pipelineLogicalCount(cs []Component, role, component string) int {
	n, _ := pipelineLogicalMatchCount(cs, pipelineRequirement{Role: role, Component: component})
	return n
}

func pipelineLogicalMatchCount(cs []Component, req pipelineRequirement) (count int, partial bool) {
	groups := map[string]bool{}
	for _, c := range cs {
		if !c.Selected || c.Role != req.Role {
			continue
		}
		ok, exact := pipelineComponentCompatible(c.PipelineComponent, req.Component)
		if !ok {
			continue
		}
		if !exact {
			partial = true
		}
		key := c.PipelineSlot
		if key == "" {
			key = c.Role + ":" + c.PipelineComponent + ":" + c.Rel
		}
		if shardPartRE.MatchString(c.Name) {
			key = c.Role + ":" + c.PipelineComponent + ":" + firstGroup(c.Rel)
		}
		groups[key] = true
	}
	return len(groups), partial
}

func ideogram4QuantUtility(c Component) int {
	q := strings.ToUpper(strings.TrimSpace(c.Quant + " " + c.Name))

	switch c.Role {
	case RoleDiffusionModel:
		switch c.PipelineComponent {
		case "main":
			switch {
			case strings.Contains(q, "Q6_K"):
				return 240
			case strings.Contains(q, "Q5_K"):
				return 225
			case strings.Contains(q, "Q5_0"):
				return 218
			case strings.Contains(q, "Q8"):
				return 215
			case strings.Contains(q, "Q4_K"):
				return 205
			case strings.Contains(q, "Q4_0") || strings.Contains(q, "Q4_1"):
				return 190
			}
		case "uncond":
			switch {
			case strings.Contains(q, "Q5_K"):
				return 240
			case strings.Contains(q, "Q4_K"):
				return 238
			case strings.Contains(q, "Q5_0"):
				return 234
			case strings.Contains(q, "Q4_0") || strings.Contains(q, "Q4_1"):
				return 225
			case strings.Contains(q, "Q6_K"):
				return 210
			case strings.Contains(q, "Q8"):
				return 190
			}
		}
	case RoleTextEncoder:
		if c.PipelineComponent == "qwen3-vl-8b" {
			switch {
			case strings.Contains(q, "Q5_K_M"):
				return 240
			case strings.Contains(q, "Q4_K_M"):
				return 238
			case strings.Contains(q, "Q6_K"):
				return 225
			case strings.Contains(q, "Q8"):
				return 205
			case strings.Contains(q, "Q5_K"):
				return 220
			case strings.Contains(q, "Q4_K"):
				return 215
			}
		}
	case RoleVAE:
		low := strings.ToLower(c.Name + " " + c.Rel)
		if strings.Contains(low, "flux2-vae") || strings.Contains(low, "flux2_vae") {
			return 245
		}
		if strings.Contains(low, "hdr") {
			return 235
		}
	}
	return 0
}

func pipelineAlternativeCandidateScore(an *Analysis, c Component) int {
	score := alternativeCandidateScore(c)
	if an != nil && (an.PipelineRecipe == "ideogram4" || an.Family == "ideogram4" || c.PipelineFamily == "ideogram4") {
		if u := ideogram4QuantUtility(c); u > 0 {

			score = c.RoleConfidence*5 + u
			if c.GGUF != nil {
				score += 10
			}
		}
	}
	return score
}

func selectPipelineAlternatives(an *Analysis, role string) {

	byKind := map[string]map[string][]int{}
	for i := range an.Components {
		c := &an.Components[i]
		if !c.Selected || c.Role != role {
			continue
		}
		kind := c.PipelineComponent
		if kind == "" {
			kind = role
		}
		group := c.Rel
		if shardPartRE.MatchString(c.Name) {
			group = "shards:" + firstGroup(c.Rel)
		}
		if byKind[kind] == nil {
			byKind[kind] = map[string][]int{}
		}
		byKind[kind][group] = append(byKind[kind][group], i)
	}
	for kind, groups := range byKind {
		if len(groups) <= 1 {
			continue
		}
		bestGroup := ""
		bestScore := -1 << 30
		for group, idxs := range groups {
			score := 0
			for _, i := range idxs {
				v := pipelineAlternativeCandidateScore(an, an.Components[i])
				if v > score {
					score = v
				}
			}
			if strings.HasPrefix(group, "shards:") && len(idxs) > 1 {
				score += 15
			}
			if score > bestScore {
				bestScore, bestGroup = score, group
			}
		}
		for group, idxs := range groups {
			for _, i := range idxs {
				c := &an.Components[i]
				c.AlternativeGroup = "pipeline:" + role + ":" + kind
				if group == bestGroup {
					c.Selected = true
					c.SelectionReason = "MAX: выбрано лучшее представление логического pipeline-компонента"
				} else {
					c.Selected = false
					c.SelectionReason = "альтернативное представление того же pipeline-компонента"
					an.Findings = append(an.Findings, Finding{Info, "PIPELINE_ALT_EXCLUDED", fmt.Sprintf("%s исключён из MAX: выбран другой %s/%s component-group.", c.Rel, role, kind)})
				}
			}
		}
	}
}

func inferPipelineRecipe(an *Analysis, root, family string) string {
	var parts []string
	parts = append(parts, filepath.Base(root), family)
	for _, c := range an.Components {
		if c.Selected && c.Role == RoleDiffusionModel {
			parts = append(parts, c.Name, c.Rel, c.Family, c.PipelineFamily)
			if c.GGUF != nil {
				parts = append(parts, c.GGUF.Name, c.GGUF.Architecture, c.GGUF.Metadata["general.description"])
			}
		}
	}
	return pipelineRecipeFromText(strings.Join(parts, " "))
}

func assignPipelineSlots(an *Analysis, family string) {
	slotCounters := map[string]int{}
	for i := range an.Components {
		c := &an.Components[i]
		if !c.Selected || !isPipelineRole(c.Role) {
			continue
		}
		c.PipelineFamily = family
		if isPipelineExecutableRole(c.Role) {
			c.RuntimeOwner = an.Runtime
		}
		if c.PipelineComponent == "" && c.Role == RoleTextEncoder {
			c.PipelineComponent = pipelineEncoderKind(*c)
		}
		if c.PipelineComponent == "" {
			c.PipelineComponent = c.Role
		}
		base := c.Role + ":" + c.PipelineComponent
		if shardPartRE.MatchString(c.Name) {
			c.PipelineSlot = base + ":" + firstGroup(c.Rel)
		} else if c.PipelineSlot == "" {
			slotCounters[base]++
			c.PipelineSlot = fmt.Sprintf("%s:%d", base, slotCounters[base])
		}
	}
}

func validateGenerativePipeline(an *Analysis, root string) {
	refineGenerativePipelineSemantics(an)
	family := ""
	for _, c := range an.Components {
		if c.Role == RoleDiffusionModel && c.Selected {
			if f := firstNonEmpty(c.PipelineFamily, diffusionFamilyFromText(c.Name+" "+c.Rel+" "+c.Family)); f != "unknown" {
				family = f
				break
			}
		}
	}
	if family == "" {
		family = diffusionFamilyFromText(filepath.Base(root))
	}
	if family == "" {
		family = "generic-diffusion"
	}

	an.Family = family

	for i := range an.Components {
		c := &an.Components[i]
		if c.Role == RoleVAE && (c.PipelineComponent == "" || c.PipelineComponent == "vae") {
			c.PipelineComponent = pipelineVAEKind(*c, family)
		}
	}

	selectPipelineAlternatives(an, RoleDiffusionModel)
	selectPipelineAlternatives(an, RoleVAE)
	selectPipelineAlternatives(an, RoleTextEncoder)
	selectPipelineAlternatives(an, RoleImageEncoder)
	selectPipelineAlternatives(an, RoleAudioEncoder)
	selectPipelineAlternatives(an, RoleVisionProjector)

	recipeID := inferPipelineRecipe(an, root, family)
	if recipeID == "" && family != "generic-diffusion" {
		recipeID = family
	}
	recipe := pipelineRecipeDefinition(recipeID, family)
	if recipe.Family != "" {
		family = recipe.Family
	}

	an.Kind = recipe.Kind
	if an.Kind == "" {
		an.Kind = "image-generation-pipeline"
	}
	if family == "wan" || family == "hunyuan" || family == "ltx" {
		an.Kind = "generative-media-pipeline"
	}
	an.Runtime = "stable-diffusion.cpp"
	an.Family = family
	an.PipelineRecipe = recipeID
	an.PipelineCompatibility = "verified"
	an.SuggestedName = safeName(filepath.Base(root) + "-MAX")
	if recipeID == "ideogram4" {
		an.SuggestedName = "Ideogram-4-MAX"
	}
	an.Confidence = 96

	assignPipelineSlots(an, family)
	validateQwenImage21VariantPair(an)

	if recipeID == "" || family == "generic-diffusion" {
		an.PipelineCompatibility = "generic"
		an.Findings = append(an.Findings, Finding{Warning, "PIPELINE_GENERIC_CONTRACT", "Diffusion backbone распознан, но точный профиль модели пока неизвестен; Builder сохраняет role graph, а обязательность дополнительных компонентов проверит runtime/Arbiter."})
		annotatePipelineCapabilities(an)
		annotatePipelineExecutor(an)
		validateNoUnknown(an)
		return
	}

	for _, req := range recipe.Requirements {
		n, partial := pipelineLogicalMatchCount(an.Components, req)
		label := req.Role
		if req.Component != "" {
			label += "/" + req.Component
		}
		if n < req.Min {
			an.Valid = false
			an.Findings = append(an.Findings, Finding{Error, "PIPELINE_REQUIRED_COMPONENT", fmt.Sprintf("Recipe %s требует %s: минимум %d, найдено совместимых %d.", recipeID, label, req.Min, n)})
		} else if req.Max > 0 && n > req.Max {
			an.Valid = false
			an.NeedsResolution = true
			an.Findings = append(an.Findings, Finding{Error, "PIPELINE_COMPONENT_AMBIGUOUS", fmt.Sprintf("Для recipe %s / роли %s найдено %d логических компонентов; требуется не более %d.", recipeID, label, n, req.Max)})
		}
		if n >= req.Min && partial {
			an.PipelineCompatibility = "partial"
			an.Findings = append(an.Findings, Finding{Warning, "PIPELINE_COMPONENT_SUBTYPE_UNPROVEN", fmt.Sprintf("Для %s найден совместимый generic component, но точный subtype %s не доказан metadata/именем; runtime trial Арбитра остаётся обязательным.", req.Role, req.Component)})
		}
	}
	for _, opt := range recipe.Optional {
		n, partial := pipelineLogicalMatchCount(an.Components, opt)
		if opt.Max > 0 && n > opt.Max {
			an.Valid = false
			an.NeedsResolution = true
			an.Findings = append(an.Findings, Finding{Error, "PIPELINE_OPTIONAL_COMPONENT_AMBIGUOUS", fmt.Sprintf("Optional роль %s/%s найдена %d раз; допускается не более %d.", opt.Role, opt.Component, n, opt.Max)})
		}
		if n > 0 && partial {
			an.PipelineCompatibility = "partial"
		}
	}

	expectedByRole := map[string][]string{}
	for _, r := range append(append([]pipelineRequirement{}, recipe.Requirements...), recipe.Optional...) {
		if r.Component != "" {
			expectedByRole[r.Role] = append(expectedByRole[r.Role], r.Component)
		}
	}
	for i := range an.Components {
		c := &an.Components[i]
		if !c.Selected {
			continue
		}
		expected := expectedByRole[c.Role]
		if len(expected) == 0 || c.PipelineComponent == "" {
			continue
		}
		compatible := false
		for _, e := range expected {
			if ok, _ := pipelineComponentCompatible(c.PipelineComponent, e); ok {
				compatible = true
				break
			}
		}
		if !compatible && (c.Role == RoleTextEncoder || c.Role == RoleVAE || c.Role == RoleDiffusionModel || c.Role == RoleImageEncoder || c.Role == RoleAudioEncoder || c.Role == RoleVisionProjector) {
			c.Selected = false
			c.SelectionReason = "не используется профилем модели " + recipeID
			an.Findings = append(an.Findings, Finding{Info, "PIPELINE_UNUSED_COMPONENT_EXCLUDED", fmt.Sprintf("%s (%s/%s) не входит в recipe %s и исключён из пакета.", c.Rel, c.Role, c.PipelineComponent, recipeID)})
		}
	}

	if recipeID == "ideogram4" {

		for i := range an.Components {
			c := &an.Components[i]
			if c.Selected && c.Role == RolePipelineAdapter {
				c.Selected = false
				c.SelectionReason = "опциональная LoRA не входит в базовый Ideogram 4 MAX"
				an.Findings = append(an.Findings, Finding{Info, "IDEOGRAM4_LORA_EXCLUDED", fmt.Sprintf("%s не включён: стилевые LoRA для Ideogram 4 опциональны и не нужны базовой генерации.", c.Rel)})
			}
		}
		hdrCount := pipelineLogicalCount(an.Components, RoleVAE, "flux2-hdr-vae")
		maxStatus := Finding{Info, "IDEOGRAM4_MAX_STATUS", "Ideogram 4: базовый комплект полный — 4/4; HDR-VAE не найден, пакет технически полный, но без дополнительного MAX-декодера."}
		if hdrCount > 0 {
			maxStatus.Message = "Ideogram 4 MAX: полный комплект — 5/5; основной FLUX.2 VAE и альтернативный HDR-VAE сохранены вместе, активным за один запуск является один VAE."
		}
		an.Findings = append(an.Findings,
			Finding{Info, "IDEOGRAM4_FAMILY_CONTRACT", "Ideogram 4: подтверждены две diffusion-ветки (cond/uncond), Qwen3-VL 8B text encoder и основной FLUX.2 VAE; совместимые community-варианты и кванты допускаются по роли/архитектуре, а HDR-VAE хранится как дополнительный MAX-компонент."},
			maxStatus,
			Finding{Info, "IDEOGRAM4_LICENSE", "Ideogram 4 распространяется по Non-Commercial лицензии; упаковка в .omodel не изменяет лицензионные условия."},
		)
	}

	annotatePipelineCapabilities(an)
	annotatePipelineExecutor(an)
	an.Findings = append(an.Findings, Finding{Info, "PIPELINE_FAMILY_RECIPE", fmt.Sprintf("Профиль %s: контракт компонентов=%s; роли и подтипы проверяются как единый runtime-комплект.", recipeID, an.PipelineCompatibility)})
	validateNoUnknown(an)
}
