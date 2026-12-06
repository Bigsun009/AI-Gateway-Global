// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

type transformersConfigEvidence struct {
	ModelType        string
	Architectures    []string
	NameOrPath       string
	IsEncoderDecoder *bool
	Source           string
}

func transformersConfigFromAnalysis(an *Analysis) (transformersConfigEvidence, bool) {
	if an == nil {
		return transformersConfigEvidence{}, false
	}

	candidates := make([]Component, 0, len(an.Components))
	for _, c := range an.Components {
		if c.TextSample == "" || strings.ToLower(c.Ext) != ".json" {
			continue
		}
		candidates = append(candidates, c)
	}
	if len(candidates) == 0 {
		return transformersConfigEvidence{}, false
	}

	score := func(c Component) int {
		n := strings.ToLower(filepath.Base(c.Rel))
		switch n {
		case "config.json":
			return 100
		case "model_config.json", "model-config.json":
			return 90
		case "generation_config.json":
			return 10
		case "tokenizer_config.json", "preprocessor_config.json", "processor_config.json", "special_tokens_map.json":
			return 0
		default:
			if c.Role == "model-config" {
				return 40
			}
			return 5
		}
	}

	bestScore := -1
	var best transformersConfigEvidence
	for _, c := range candidates {
		s := score(c)
		if s <= 0 || s < bestScore {
			continue
		}
		var raw struct {
			ModelType        string   `json:"model_type"`
			Architectures    []string `json:"architectures"`
			NameOrPath       string   `json:"_name_or_path"`
			IsEncoderDecoder *bool    `json:"is_encoder_decoder"`
		}
		if err := json.Unmarshal([]byte(c.TextSample), &raw); err != nil {
			continue
		}
		if strings.TrimSpace(raw.ModelType) == "" && len(raw.Architectures) == 0 && raw.IsEncoderDecoder == nil {
			continue
		}
		bestScore = s
		best = transformersConfigEvidence{
			ModelType:        strings.ToLower(strings.TrimSpace(raw.ModelType)),
			Architectures:    append([]string(nil), raw.Architectures...),
			NameOrPath:       strings.TrimSpace(raw.NameOrPath),
			IsEncoderDecoder: raw.IsEncoderDecoder,
			Source:           c.Rel,
		}
	}
	if bestScore < 0 {
		return transformersConfigEvidence{}, false
	}
	return best, true
}

func (e transformersConfigEvidence) architectureText() string {
	return strings.ToLower(strings.Join(e.Architectures, " "))
}

func (e transformersConfigEvidence) provesWhisper() bool {
	return e.ModelType == "whisper" || strings.Contains(e.architectureText(), "whisper")
}

func (e transformersConfigEvidence) provesTextSeq2Seq() bool {
	if e.provesWhisper() || e.IsEncoderDecoder == nil || !*e.IsEncoderDecoder {
		return false
	}
	switch e.ModelType {
	case "t5", "mt5", "umt5", "longt5", "bart", "mbart", "marian", "pegasus", "led", "fsmt", "blenderbot", "blenderbot-small", "m2m_100", "nllb-moe":
		return true
	}
	arch := e.architectureText()
	known := []string{
		"t5forconditionalgeneration", "bartforconditionalgeneration", "mbartforconditionalgeneration",
		"marianmtmodel", "pegasusforconditionalgeneration", "ledforconditionalgeneration",
		"fsmtforconditionalgeneration", "blenderbotforconditionalgeneration", "m2m100forconditionalgeneration",
	}
	for _, marker := range known {
		if strings.Contains(arch, marker) {
			return true
		}
	}
	return false
}

func looksLikeTextSeq2SeqONNX(an *Analysis) bool {
	cfg, ok := transformersConfigFromAnalysis(an)
	if !ok || !cfg.provesTextSeq2Seq() {
		return false
	}
	haveEncoder := false
	haveDecoder := false
	for _, c := range an.Components {
		if c.Format != "onnx" {
			continue
		}
		switch c.Role {
		case "encoder":
			haveEncoder = true
		case "decoder", "decoder-with-past", "decoder-merged":
			haveDecoder = true
		}
	}
	return haveEncoder && haveDecoder
}
