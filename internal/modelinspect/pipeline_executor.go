// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"fmt"
	"sort"
	"strings"
)

const pipelineExecutorName = "stable-diffusion.cpp"

type pipelineExecutorCapability struct {
	ID            string
	Status        string
	Mode          string
	API           string
	RequiredSlots []string
	Inputs        []pipelineCapabilityInput
	Context       map[string]string
	Request       map[string]string
}

func pipelineExecutorSlotFor(role, component string) string {
	switch role {
	case RoleDiffusionModel:
		if component == "high-noise" {
			return "high_noise_diffusion_model"
		}
		if component == "unconditional" || component == "uncond" {
			return "uncond_diffusion_model"
		}
		return "diffusion_model"
	case RoleVAE:
		if component == "flux2-hdr-vae" {

			return ""
		}
		return "vae"
	case RoleTextEncoder:
		switch component {
		case "clip-l":
			return "clip_l"
		case "clip-g":
			return "clip_g"
		case "t5xxl", "umt5xxl", "t5", "umt5":
			return "t5xxl"
		default:
			return "llm"
		}
	case RoleImageEncoder:
		return "clip_vision"
	case RoleVisionProjector:
		return "llm_vision"
	case RoleAudioEncoder:
		return "audio_encoder"
	case RoleControlNet:
		return "control_net"
	case "tokenizer":
		return "tokenizer"
	case RolePipelineAdapter:
		if component == "ip-adapter" {
			return "ip_adapter"
		}
	}
	return ""
}

func pipelineExecutorKnownSlot(slot string) bool {
	switch slot {
	case "diffusion_model", "high_noise_diffusion_model", "uncond_diffusion_model",
		"clip_l", "clip_g", "clip_vision", "t5xxl", "llm", "llm_vision", "tokenizer",
		"vae", "audio_encoder", "control_net", "ip_adapter":
		return true
	}
	return false
}

func executorVAEFormat(recipe string) string {
	switch recipe {
	case "flux1", "z-image", "z-image-turbo":
		return "flux"
	case "flux2-dev", "flux2-klein", "flux2-klein-4b", "flux2-klein-9b", "flux3", "flux3-klein", "flux3-klein-base", "ideogram4":
		return "flux2"
	case "sd3", "sd3.5":
		return "sd3"
	case "wan2.1-t2v", "wan2.1-i2v", "wan2.1-flf2v", "wan2.2-t2v-a14b", "wan2.2-i2v-a14b", "wan2.2-ti2v-5b", "wan2.2-s2v", "wan":
		return "wan"
	}
	return "auto"
}

func executorAPIForMode(mode string) string {
	switch mode {
	case "img_gen":
		return "generate_image"
	case "vid_gen":
		return "generate_video"
	}
	return ""
}

func slotsForRecipe(an *Analysis) []string {
	if an == nil {
		return nil
	}
	recipe := pipelineRecipeDefinition(an.PipelineRecipe, an.Family)
	var slots []string
	for _, r := range recipe.Requirements {
		if s := pipelineExecutorSlotFor(r.Role, r.Component); s != "" {
			slots = append(slots, s)
		}
	}
	sort.Strings(slots)
	return uniqueExecutorStrings(slots)
}

func uniqueExecutorStrings(xs []string) []string {
	if len(xs) == 0 {
		return nil
	}
	sort.Strings(xs)
	out := xs[:0]
	for _, x := range xs {
		if len(out) == 0 || out[len(out)-1] != x {
			out = append(out, x)
		}
	}
	return out
}

func pipelineExecutorCapabilities(an *Analysis) []pipelineExecutorCapability {
	if an == nil {
		return nil
	}
	base := slotsForRecipe(an)
	evals := evaluatePipelineCapabilities(an)
	out := make([]pipelineExecutorCapability, 0, len(evals))
	for _, ev := range evals {
		c := pipelineExecutorCapability{
			ID: ev.Def.ID, Status: ev.Status, Mode: ev.Def.RuntimeMode,
			API: executorAPIForMode(ev.Def.RuntimeMode), Inputs: append([]pipelineCapabilityInput{}, ev.Def.Inputs...),
			Context: map[string]string{}, Request: map[string]string{},
		}
		c.RequiredSlots = append(c.RequiredSlots, base...)
		for _, r := range ev.Def.Requires {
			if s := pipelineExecutorSlotFor(r.Role, r.Component); s != "" {
				c.RequiredSlots = append(c.RequiredSlots, s)
			}
		}
		c.RequiredSlots = uniqueExecutorStrings(c.RequiredSlots)
		vf := executorVAEFormat(an.PipelineRecipe)
		if vf != "auto" {
			c.Context["vae_format"] = vf
		}
		for k, v := range ev.Def.Constraints {
			switch {
			case strings.HasPrefix(k, "model_arg."):
				c.Context["model_args."+strings.TrimPrefix(k, "model_arg.")] = v
			case k == "reference_preset":
				c.Request["reference_preset"] = v
			case k == "fps", k == "audio_format", k == "audio_sample_rate_runtime", k == "steps", k == "cfg_scale", k == "sampling_method":
				c.Request[k] = v
			}
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func annotatePipelineExecutor(an *Analysis) {
	if an == nil || !(an.Kind == "image-generation-pipeline" || an.Kind == "generative-media-pipeline") {
		return
	}

	caps := pipelineExecutorCapabilities(an)
	if len(caps) == 0 {
		an.PipelineExecutorContract = "generic"
		return
	}
	an.PipelineExecutorContract = "verified"
	if an.PipelineCompatibility == "partial" || an.PipelineCapabilityContract == "partial" {
		an.PipelineExecutorContract = "partial"
	}
	for _, c := range caps {
		if c.API == "" || (c.Mode != "img_gen" && c.Mode != "vid_gen") {
			an.PipelineExecutorContract = "partial"
		}
		for _, s := range c.RequiredSlots {
			if !pipelineExecutorKnownSlot(s) {
				an.PipelineExecutorContract = "partial"
			}
		}
	}
	an.Findings = append(an.Findings, Finding{Info, "PIPELINE_EXECUTOR_CONTRACT", fmt.Sprintf("Executor contract=%s; runtime=%s; capability modes привязаны к native img_gen/vid_gen и библиотечным generate_image/generate_video.", an.PipelineExecutorContract, pipelineExecutorName)})
}
