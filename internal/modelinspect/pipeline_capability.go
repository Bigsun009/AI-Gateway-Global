// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"fmt"
	"sort"
	"strings"
)

type pipelineCapabilityInput struct {
	Name string
	Min  int
	Max  int // 0 means no declared upper bound
}

type pipelineCapabilityDef struct {
	ID          string
	RuntimeMode string
	Output      string
	Inputs      []pipelineCapabilityInput
	Requires    []pipelineRequirement
	Constraints map[string]string
}

type pipelineCapabilityEval struct {
	Def     pipelineCapabilityDef
	Status  string // verified | partial | unavailable
	Missing []string
}

func capInput(name string, min, max int) pipelineCapabilityInput {
	return pipelineCapabilityInput{Name: name, Min: min, Max: max}
}

func capDef(id, runtimeMode, output string, inputs []pipelineCapabilityInput) pipelineCapabilityDef {
	return pipelineCapabilityDef{ID: id, RuntimeMode: runtimeMode, Output: output, Inputs: inputs, Constraints: map[string]string{}}
}

func selectedDiffusionDescriptor(an *Analysis) string {
	var xs []string
	for _, c := range an.Components {
		if !c.Selected || c.Role != RoleDiffusionModel {
			continue
		}
		xs = append(xs, c.Name, c.Rel, c.Family, c.PipelineFamily)
		if c.GGUF != nil {
			xs = append(xs, c.GGUF.Name, c.GGUF.Architecture, c.GGUF.Metadata["general.description"])
		}
	}
	return strings.ToLower(strings.Join(xs, " "))
}

func selectedEncoderUsesGGUF(an *Analysis, component string) bool {
	for _, c := range an.Components {
		if !c.Selected || c.Role != RoleTextEncoder || !strings.EqualFold(c.Format, "gguf") {
			continue
		}
		if ok, _ := pipelineComponentCompatible(c.PipelineComponent, component); ok {
			return true
		}
	}
	return false
}

func pipelineCapabilityDefinitions(an *Analysis) []pipelineCapabilityDef {
	if an == nil {
		return nil
	}
	prompt := []pipelineCapabilityInput{capInput("prompt", 1, 1)}
	imageEdit := []pipelineCapabilityInput{capInput("prompt", 1, 1), capInput("reference_image", 1, 0)}
	img2img := []pipelineCapabilityInput{capInput("prompt", 1, 1), capInput("init_image", 1, 1)}
	t2v := []pipelineCapabilityInput{capInput("prompt", 1, 1)}
	i2v := []pipelineCapabilityInput{capInput("prompt", 1, 1), capInput("init_image", 1, 1)}
	flf2v := []pipelineCapabilityInput{capInput("prompt", 1, 1), capInput("start_image", 1, 1), capInput("end_image", 1, 1)}
	s2v := []pipelineCapabilityInput{capInput("prompt", 1, 1), capInput("init_image", 1, 1), capInput("audio", 1, 1)}

	image := func(id string, in []pipelineCapabilityInput) pipelineCapabilityDef {
		return capDef(id, "img_gen", "image", in)
	}
	video := func(id string, in []pipelineCapabilityInput) pipelineCapabilityDef {
		d := capDef(id, "vid_gen", "video", in)
		d.Constraints["runtime_api"] = "generate_video"
		return d
	}

	var out []pipelineCapabilityDef
	desc := selectedDiffusionDescriptor(an)
	switch an.PipelineRecipe {
	case "ideogram4":
		out = append(out, image("txt2img", prompt))
	case "flux1":
		out = append(out, image("txt2img", prompt))
		if strings.Contains(desc, "kontext") {
			d := image("image-edit", imageEdit)
			d.Constraints["reference_preset"] = "flux_kontext"
			out = append(out, d)
		}
	case "flux2-dev", "flux2-klein", "flux2-klein-4b", "flux2-klein-9b":
		out = append(out, image("txt2img", prompt))
		d := image("image-edit", imageEdit)
		d.Constraints["reference_preset"] = "flux2"
		out = append(out, d)
	case "flux3", "flux3-klein", "flux3-klein-base":
		out = append(out, image("txt2img", prompt))
		d := image("image-edit", []pipelineCapabilityInput{capInput("prompt", 1, 1), capInput("reference_image", 1, 10)})
		d.Constraints["reference_preset"] = "flux2"
		out = append(out, d)
	case "qwen-image":
		if strings.Contains(desc, "edit") {
			d := image("image-edit", imageEdit)
			d.Constraints["reference_preset"] = "qwen"
			if selectedEncoderUsesGGUF(an, "qwen2.5-vl-7b") {
				d.Requires = append(d.Requires, pipelineRequirement{Role: RoleVisionProjector, Component: "llm-vision", Min: 1, Max: 1})
			}
			if strings.Contains(desc, "2511") {
				d.Constraints["model_arg.qwen_image_zero_cond_t"] = "true"
			}
			out = append(out, d)
		} else {
			out = append(out, image("txt2img", prompt))
		}
	case "qwen-image-2.1":
		out = append(out, image("txt2img", prompt))
		d := image("image-edit", imageEdit)
		d.Constraints["reference_preset"] = "qwen"
		if selectedEncoderUsesGGUF(an, "qwen3-vl-8b") {
			d.Requires = append(d.Requires, pipelineRequirement{Role: RoleVisionProjector, Component: "llm-vision", Min: 1, Max: 1})
		}
		out = append(out, d)
	case "z-image-turbo":
		d := image("txt2img", prompt)
		d.Constraints["steps"] = "8"
		d.Constraints["cfg_scale"] = "1.0"
		d.Constraints["sampling_method"] = "euler"
		out = append(out, d)
	case "z-image":
		out = append(out, image("txt2img", prompt))
	case "sdxl", "sd3", "sd3.5":
		out = append(out, image("txt2img", prompt), image("img2img", img2img))
	case "wan2.1-t2v", "wan2.2-t2v-a14b":
		out = append(out, video("t2v", t2v))
	case "wan2.1-i2v":
		out = append(out, video("i2v", i2v))
	case "wan2.1-flf2v":
		out = append(out, video("flf2v", flf2v))
	case "wan2.2-i2v-a14b":
		out = append(out, video("i2v", i2v), video("flf2v", flf2v))
	case "wan2.2-ti2v-5b":
		out = append(out, video("t2v", t2v), video("i2v", i2v))
	case "wan2.2-s2v":
		d := video("s2v", s2v)
		d.Constraints["fps"] = "16"
		d.Constraints["audio_format"] = "wav"
		d.Constraints["audio_sample_rate_runtime"] = "16000"
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func evaluatePipelineCapabilities(an *Analysis) []pipelineCapabilityEval {
	defs := pipelineCapabilityDefinitions(an)
	out := make([]pipelineCapabilityEval, 0, len(defs))
	for _, d := range defs {
		ev := pipelineCapabilityEval{Def: d, Status: "verified"}
		if an.PipelineCompatibility == "partial" {
			ev.Status = "partial"
		}
		for _, req := range d.Requires {
			n, partial := pipelineLogicalMatchCount(an.Components, req)
			if n < req.Min {
				ev.Status = "unavailable"
				ev.Missing = append(ev.Missing, req.Role+":"+req.Component)
				continue
			}
			if req.Max > 0 && n > req.Max {
				ev.Status = "unavailable"
				ev.Missing = append(ev.Missing, fmt.Sprintf("%s:%s:ambiguous", req.Role, req.Component))
				continue
			}
			if partial && ev.Status == "verified" {
				ev.Status = "partial"
			}
		}
		sort.Strings(ev.Missing)
		out = append(out, ev)
	}
	return out
}

func pipelineCapabilityContract(an *Analysis) string {
	if an == nil || an.PipelineCompatibility == "generic" || len(pipelineCapabilityDefinitions(an)) == 0 {
		return "generic"
	}
	if an.PipelineCompatibility == "partial" {
		return "partial"
	}
	return "verified"
}

func annotatePipelineCapabilities(an *Analysis) {
	if an == nil {
		return
	}
	an.PipelineCapabilityContract = pipelineCapabilityContract(an)
	evals := evaluatePipelineCapabilities(an)
	var available, unavailable []string
	for _, ev := range evals {
		switch ev.Status {
		case "verified", "partial":
			available = append(available, ev.Def.ID+":"+ev.Status)
		case "unavailable":
			unavailable = append(unavailable, ev.Def.ID)
			an.Findings = append(an.Findings, Finding{Warning, "PIPELINE_CAPABILITY_UNAVAILABLE", fmt.Sprintf("Режим %s известен для recipe %s, но этот пакет его не доказывает: отсутствует %s. Остальные режимы пакета сохраняются.", ev.Def.ID, an.PipelineRecipe, strings.Join(ev.Missing, ", "))})
		}
	}
	if len(available) > 0 {
		an.Findings = append(an.Findings, Finding{Info, "PIPELINE_CAPABILITY_CONTRACT", fmt.Sprintf("Capability contract=%s; доступные режимы: %s.", an.PipelineCapabilityContract, strings.Join(available, ", "))})
	}
	if len(unavailable) > 0 {
		sort.Strings(unavailable)
	}
}
