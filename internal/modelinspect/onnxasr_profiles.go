// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

const (
	parakeetTDTv3CanonicalFamily   = "Parakeet-TDT-0.6B-v3"
	gigaAMV3E2ERNNTCanonicalFamily = "GigaAM-v3-E2E-RNNT"
	roleAudioPreprocessor          = "audio-preprocessor"
)

type onnxASRConfig struct {
	ModelType         string `json:"model_type"`
	Version           string `json:"version"`
	FeaturesSize      int    `json:"features_size"`
	SubsamplingFactor int    `json:"subsampling_factor"`
	MaxTokensPerStep  int    `json:"max_tokens_per_step"`
}

func parseONNXASRConfig(c Component) (onnxASRConfig, bool) {
	var cfg onnxASRConfig
	if !strings.EqualFold(filepath.Base(c.Rel), "config.json") || c.TextSample == "" {
		return cfg, false
	}
	if err := json.Unmarshal([]byte(c.TextSample), &cfg); err != nil {
		return onnxASRConfig{}, false
	}
	cfg.ModelType = strings.ToLower(strings.TrimSpace(cfg.ModelType))
	cfg.Version = strings.ToLower(strings.TrimSpace(cfg.Version))
	return cfg, cfg.ModelType != ""
}

func refineONNXASRPackage(an *Analysis, root string) bool {
	if an == nil {
		return false
	}
	for i := range an.Components {
		cfg, ok := parseONNXASRConfig(an.Components[i])
		if !ok {
			continue
		}
		switch {
		case cfg.ModelType == "nemo-conformer-tdt" && cfg.FeaturesSize == 128 && cfg.SubsamplingFactor == 8:
			validateParakeetTDTv3ONNXASR(an, root, i, cfg)
			return true
		case cfg.ModelType == "gigaam" && cfg.Version == "v3" && cfg.FeaturesSize == 64 && cfg.SubsamplingFactor == 4:
			if hasGigaAMV3E2ERNNTFiles(an.Components) {
				validateGigaAMV3E2ERNNTONNXASR(an, root, i, cfg)
				return true
			}
		}
	}
	return false
}

func lowerBase(c Component) string { return strings.ToLower(filepath.Base(c.Rel)) }

func setONNXASRRole(c *Component, role, reason string) {
	setRole(c, role, 100, "onnx-asr:"+reason)
	c.Runtime = "onnxruntime"
}

func markONNXASRAlternative(c *Component, group, reason string) {
	c.Selected = false
	c.AlternativeGroup = group
	c.SelectionReason = reason
	if c.Role == "unknown" || c.Role == "model" || c.Role == "encoder" || c.Role == "decoder" || c.Role == "decoder-joiner" || c.Role == "joiner" || c.Role == "onnx-external-weights" {
		c.Role = "alternative"
		c.RoleConfidence = 100
		c.RoleSource = "onnx-asr:alternative"
	}
}

func validateParakeetTDTv3ONNXASR(an *Analysis, root string, cfgIdx int, cfg onnxASRConfig) {
	int8 := map[string]int{}
	fp32 := map[string]int{}
	shared := map[string]int{}
	for i := range an.Components {
		name := lowerBase(an.Components[i])
		switch name {
		case "encoder-model.int8.onnx", "decoder_joint-model.int8.onnx":
			int8[name] = i
		case "encoder-model.onnx", "encoder-model.onnx.data", "decoder_joint-model.onnx":
			fp32[name] = i
		case "nemo128.onnx", "vocab.txt", "config.json":
			shared[name] = i
		}
	}

	int8Complete := len(int8) == 2
	_, fp32Encoder := fp32["encoder-model.onnx"]
	_, fp32Data := fp32["encoder-model.onnx.data"]
	_, fp32Decoder := fp32["decoder_joint-model.onnx"]
	fp32Complete := fp32Encoder && fp32Data && fp32Decoder

	precision := ""
	switch {
	case int8Complete:
		precision = "int8"
	case fp32Complete:
		precision = "fp32"
	default:
		precision = "incomplete"
	}

	for i := range an.Components {
		c := &an.Components[i]
		name := lowerBase(*c)
		switch name {
		case "config.json":
			if i == cfgIdx {
				setRole(c, "model-config", 100, "onnx-asr:parakeet-config")
				c.Selected = true
			} else {
				markONNXASRAlternative(c, "parakeet-config", "выбран config.json, который подтверждает nemo-conformer-tdt v3")
			}
		case "vocab.txt":
			setRole(c, "vocab", 100, "onnx-asr:parakeet-vocab")
			c.Selected = true
		case "nemo128.onnx":
			setONNXASRRole(c, roleAudioPreprocessor, "parakeet-nemo128")
			c.Selected = true
		case "encoder-model.int8.onnx":
			if precision == "int8" {
				setONNXASRRole(c, "encoder", "parakeet-encoder-int8")
				c.Selected = true
				c.Variant = "int8"
			} else {
				markONNXASRAlternative(c, "parakeet-precision", "выбран согласованный fp32-комплект")
			}
		case "decoder_joint-model.int8.onnx":
			if precision == "int8" {
				setONNXASRRole(c, "decoder-joiner", "parakeet-decoder-joint-int8")
				c.Selected = true
				c.Variant = "int8"
			} else {
				markONNXASRAlternative(c, "parakeet-precision", "выбран согласованный fp32-комплект")
			}
		case "encoder-model.onnx":
			if precision == "fp32" {
				setONNXASRRole(c, "encoder", "parakeet-encoder-fp32")
				c.Selected = true
				c.Variant = "fp32"
			} else {
				markONNXASRAlternative(c, "parakeet-precision", "int8-комплект имеет приоритет для данного профиля")
			}
		case "encoder-model.onnx.data":
			if precision == "fp32" {
				setRole(c, "onnx-external-weights", 100, "onnx-asr:parakeet-encoder-data")
				c.Runtime = "onnxruntime"
				c.Selected = true
				c.Variant = "fp32"
			} else {
				markONNXASRAlternative(c, "parakeet-precision", "внешние fp32-веса не нужны выбранному int8-комплекту")
			}
		case "decoder_joint-model.onnx":
			if precision == "fp32" {
				setONNXASRRole(c, "decoder-joiner", "parakeet-decoder-joint-fp32")
				c.Selected = true
				c.Variant = "fp32"
			} else {
				markONNXASRAlternative(c, "parakeet-precision", "int8-комплект имеет приоритет для данного профиля")
			}
		}
	}

	an.Family = parakeetTDTv3CanonicalFamily
	an.Runtime = "onnxruntime"
	an.Kind = "parakeet-tdt-0.6b-v3-onnx-asr"
	an.PipelineRecipe = "onnx-asr:nemo-conformer-tdt"
	an.PipelineExecutorContract = "embedded onnxruntime + onnx-asr-compatible TDT preprocessing/decoding"
	an.Confidence = 99
	if precision == "int8" {
		an.SuggestedName = "Parakeet-TDT-0.6B-v3-INT8"
	} else if precision == "fp32" {
		an.SuggestedName = "Parakeet-TDT-0.6B-v3-FP32"
	} else {
		an.SuggestedName = "Parakeet-TDT-0.6B-v3"
	}

	missing := make([]string, 0, 5)
	if _, ok := shared["config.json"]; !ok {
		missing = append(missing, "config.json")
	}
	if _, ok := shared["vocab.txt"]; !ok {
		missing = append(missing, "vocab.txt")
	}
	if _, ok := shared["nemo128.onnx"]; !ok {
		missing = append(missing, "nemo128.onnx")
	}
	if precision == "incomplete" {
		missing = append(missing, "согласованная пара encoder + decoder_joint одной точности")
	}
	if len(missing) > 0 {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "PARAKEET_TDT_V3_INCOMPLETE", "Неполный Parakeet-TDT-v3 комплект: отсутствует " + strings.Join(missing, ", ") + "."})
	}
	if precision == "int8" && len(fp32) > 0 {
		an.Findings = append(an.Findings, Finding{Info, "PARAKEET_TDT_V3_FP32_EXCLUDED", "Одновременно обнаружены fp32-файлы; для профиля int8 они исключены как альтернативная точность. Смешивание encoder/decoder разных точностей запрещено."})
	}
	if precision != "incomplete" && len(missing) == 0 {
		an.Findings = append(an.Findings, Finding{Info, "PARAKEET_TDT_V3_BUNDLE", fmt.Sprintf("Распознан полный Parakeet-TDT-0.6B-v3 %s комплект: encoder + decoder_joint + nemo128 preprocessor + vocab + config.", strings.ToUpper(precision))})
	}
	an.Findings = append(an.Findings, Finding{Info, "ONNX_ASR_EMBEDDED_CONTRACT", "Пакет использует layout onnx-asr, но .omodel format 1 фиксирует фактический reader runtime=onnxruntime; Python/onnx-asr не становится внешней зависимостью OmniLoom."})
	validateNoUnknown(an)
	_ = cfg
	_ = root
}

func hasGigaAMV3E2ERNNTFiles(cs []Component) bool {
	for _, c := range cs {
		if strings.HasPrefix(lowerBase(c), "v3_e2e_rnnt_") {
			return true
		}
	}
	return false
}

func isGigaAMKnownAlternative(name string) bool {
	return strings.HasPrefix(name, "v3_ctc") || strings.HasPrefix(name, "v3_rnnt") || strings.HasPrefix(name, "v3_e2e_ctc") ||
		(strings.HasPrefix(name, "v3_e2e_rnnt_") && !strings.Contains(name, ".int8."))
}

func validateGigaAMV3E2ERNNTONNXASR(an *Analysis, root string, cfgIdx int, cfg onnxASRConfig) {
	wanted := map[string]bool{
		"v3_e2e_rnnt_encoder.int8.onnx": true,
		"v3_e2e_rnnt_decoder.int8.onnx": true,
		"v3_e2e_rnnt_joint.int8.onnx":   true,
		"v3_e2e_rnnt_vocab.txt":         true,
		"config.json":                   true,
	}
	present := map[string]int{}
	for i := range an.Components {
		name := lowerBase(an.Components[i])
		if wanted[name] || name == "v3_e2e_rnnt.yaml" {
			present[name] = i
		}
	}

	for i := range an.Components {
		c := &an.Components[i]
		name := lowerBase(*c)
		switch name {
		case "config.json":
			if i == cfgIdx {
				setRole(c, "model-config", 100, "onnx-asr:gigaam-config")
				c.Selected = true
			} else {
				markONNXASRAlternative(c, "gigaam-config", "выбран config.json, который подтверждает GigaAM v3")
			}
		case "v3_e2e_rnnt_encoder.int8.onnx":
			setONNXASRRole(c, "encoder", "gigaam-e2e-rnnt-encoder-int8")
			c.Selected = true
			c.Variant = "int8"
		case "v3_e2e_rnnt_decoder.int8.onnx":
			setONNXASRRole(c, "decoder", "gigaam-e2e-rnnt-decoder-int8")
			c.Selected = true
			c.Variant = "int8"
		case "v3_e2e_rnnt_joint.int8.onnx":
			setONNXASRRole(c, "joiner", "gigaam-e2e-rnnt-joint-int8")
			c.Selected = true
			c.Variant = "int8"
		case "v3_e2e_rnnt_vocab.txt":
			setRole(c, "vocab", 100, "onnx-asr:gigaam-e2e-rnnt-vocab")
			c.Selected = true
		case "v3_e2e_rnnt.yaml":
			setRole(c, "model-config", 96, "onnx-asr:gigaam-source-yaml")
			c.Selected = true
			c.SelectionReason = "опциональный исходный GigaAM профиль; полезен для provenance, но не требуется текущим onnx-asr loader"
		default:
			if isGigaAMKnownAlternative(name) {
				markONNXASRAlternative(c, "gigaam-v3-variant", "выбран GigaAM-v3 E2E-RNNT INT8; другая архитектура/точность не смешивается")
			}
		}
	}

	an.Family = gigaAMV3E2ERNNTCanonicalFamily
	an.Runtime = "onnxruntime"
	an.Kind = "gigaam-v3-e2e-rnnt-onnx-asr"
	an.PipelineRecipe = "onnx-asr:gigaam-v3-e2e-rnnt"
	an.PipelineExecutorContract = "embedded onnxruntime + onnx-asr-compatible GigaAM preprocessing/RNNT decoding"
	an.SuggestedName = "GigaAM-v3-E2E-RNNT-INT8"
	an.Confidence = 99

	missing := []string{}
	for _, name := range []string{"v3_e2e_rnnt_encoder.int8.onnx", "v3_e2e_rnnt_decoder.int8.onnx", "v3_e2e_rnnt_joint.int8.onnx", "v3_e2e_rnnt_vocab.txt", "config.json"} {
		if _, ok := present[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "GIGAAM_V3_E2E_RNNT_INCOMPLETE", "Неполный GigaAM-v3 E2E-RNNT INT8 комплект: отсутствует " + strings.Join(missing, ", ") + "."})
	} else {
		an.Findings = append(an.Findings, Finding{Info, "GIGAAM_V3_E2E_RNNT_BUNDLE", "Распознан полный GigaAM-v3 E2E-RNNT INT8 комплект: encoder + decoder + joint + vocab + config.json."})
	}
	if _, ok := present["v3_e2e_rnnt.yaml"]; ok {
		an.Findings = append(an.Findings, Finding{Info, "GIGAAM_V3_YAML_OPTIONAL", "v3_e2e_rnnt.yaml включён как дополнительный профиль/provenance; текущий onnx-asr loader не требует YAML для запуска E2E-RNNT."})
	} else {
		an.Findings = append(an.Findings, Finding{Info, "GIGAAM_V3_YAML_NOT_REQUIRED", "v3_e2e_rnnt.yaml отсутствует: это не делает пакет неполным, потому что текущий onnx-asr E2E-RNNT loader разрешает модель по config.json и четырём runtime-файлам."})
	}
	if cfg.MaxTokensPerStep != 0 && cfg.MaxTokensPerStep != 3 {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "GIGAAM_V3_CONFIG_CONFLICT", fmt.Sprintf("config.json имеет max_tokens_per_step=%d, ожидалось 3 для проверенного GigaAM-v3 профиля.", cfg.MaxTokensPerStep)})
	}
	an.Findings = append(an.Findings, Finding{Info, "ONNX_ASR_EMBEDDED_CONTRACT", "Пакет использует layout onnx-asr, но .omodel format 1 фиксирует фактический reader runtime=onnxruntime; Python/onnx-asr не становится внешней зависимостью OmniLoom."})
	validateNoUnknown(an)
	_ = root
}

func readZipPayloadSmall(entries map[string]*zip.File, p *format1Payload, limit int64) ([]byte, error) {
	if p == nil {
		return nil, fmt.Errorf("payload отсутствует")
	}
	z := entries[strings.ToLower(p.Path)]
	if z == nil {
		return nil, fmt.Errorf("ZIP entry отсутствует")
	}
	if int64(z.UncompressedSize64) > limit {
		return nil, fmt.Errorf("payload превышает лимит %d", limit)
	}
	r, err := z.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(io.LimitReader(r, limit+1))
}

func verifyONNXASRReplay(r *OModelReplayReport, pm *format1Manifest, entries map[string]*zip.File, container io.ReaderAt, containerSize int64) {
	_ = container
	_ = containerSize
	if r == nil || pm == nil || !strings.EqualFold(strings.TrimSpace(pm.KV["runtime"]), "onnxruntime") {
		return
	}
	family := strings.ToLower(strings.TrimSpace(pm.KV["family"]))
	switch {
	case strings.Contains(family, "parakeet-tdt-0.6b-v3"):
		verifyParakeetTDTv3Replay(r, pm, entries)
	case strings.Contains(family, "gigaam-v3-e2e-rnnt"):
		verifyGigaAMV3E2ERNNTReplay(r, pm, entries)
	}
}

func verifyParakeetTDTv3Replay(r *OModelReplayReport, pm *format1Manifest, entries map[string]*zip.File) {
	counts := map[string]int{}
	var cfg *format1Payload
	for i := range pm.Payloads {
		p := &pm.Payloads[i]
		counts[p.Role]++
		if strings.EqualFold(p.Name, "config.json") {
			cfg = p
		}
	}
	for role, want := range map[string]int{"encoder": 1, "decoder-joiner": 1, roleAudioPreprocessor: 1, "vocab": 1} {
		if counts[role] != want {
			r.addFinding(Error, "PARAKEET_TDT_V3_REPLAY_ROLE", fmt.Sprintf("Parakeet-TDT-v3 требует role=%s ровно %d; найдено %d.", role, want, counts[role]))
		}
	}
	b, err := readZipPayloadSmall(entries, cfg, 64<<10)
	if err != nil {
		r.addFinding(Error, "PARAKEET_TDT_V3_REPLAY_CONFIG", "Не удалось прочитать config.json: "+err.Error())
		return
	}
	var c onnxASRConfig
	if json.Unmarshal(b, &c) != nil || !strings.EqualFold(c.ModelType, "nemo-conformer-tdt") || c.FeaturesSize != 128 || c.SubsamplingFactor != 8 {
		r.addFinding(Error, "PARAKEET_TDT_V3_REPLAY_CONFIG", "config.json не подтверждает nemo-conformer-tdt / features_size=128 / subsampling_factor=8.")
	}
}

func verifyGigaAMV3E2ERNNTReplay(r *OModelReplayReport, pm *format1Manifest, entries map[string]*zip.File) {
	counts := map[string]int{}
	var cfg *format1Payload
	for i := range pm.Payloads {
		p := &pm.Payloads[i]
		counts[p.Role]++
		if strings.EqualFold(p.Name, "config.json") {
			cfg = p
		}
	}
	for role, want := range map[string]int{"encoder": 1, "decoder": 1, "joiner": 1, "vocab": 1} {
		if counts[role] != want {
			r.addFinding(Error, "GIGAAM_V3_REPLAY_ROLE", fmt.Sprintf("GigaAM-v3 E2E-RNNT требует role=%s ровно %d; найдено %d.", role, want, counts[role]))
		}
	}
	b, err := readZipPayloadSmall(entries, cfg, 64<<10)
	if err != nil {
		r.addFinding(Error, "GIGAAM_V3_REPLAY_CONFIG", "Не удалось прочитать config.json: "+err.Error())
		return
	}
	var c onnxASRConfig
	if json.Unmarshal(b, &c) != nil || !strings.EqualFold(c.ModelType, "gigaam") || !strings.EqualFold(c.Version, "v3") || c.FeaturesSize != 64 || c.SubsamplingFactor != 4 {
		r.addFinding(Error, "GIGAAM_V3_REPLAY_CONFIG", "config.json не подтверждает GigaAM v3 / features_size=64 / subsampling_factor=4.")
	}
}
