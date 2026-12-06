// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	NeMoSpeechRuntime         = "nemo-speech.cpp"
	NeMoSpeechValidatedCommit = "e790e463b2913cff9f989a3df224c587f14b4c5c"
)

type neMoSpeechKind int

const (
	neMoUnknown neMoSpeechKind = iota
	neMoASR
	neMoVAD
	neMoDiarizer
	neMoPnC
	neMoMagpieTTS
	neMoNanoCodec
	neMoSALMDecoder
	neMoSALMEncoder
	neMoS2SComponent
)

type neMoSpeechContract struct {
	Kind          neMoSpeechKind
	Architecture  string
	Variant       string
	HeadType      string
	SampleRate    uint64
	TokenizerProf string
	TextVocab     uint64
	FrameStack    uint64
	CheckpointID  string
	SpeechModel   string
	Components    []string
}

func neMoMeta(info *GGUFInfo, key string) string {
	if info == nil {
		return ""
	}
	return strings.TrimSpace(info.Metadata[key])
}

func neMoMetaUint(info *GGUFInfo, key string) uint64 {
	v, _ := ggufMetaUintExact(info, key)
	return v
}

func hasAllTensorPrefixes(info *GGUFInfo, prefixes ...string) bool {
	for _, p := range prefixes {
		if !ggufHasTensorPrefix(info, p) {
			return false
		}
	}
	return true
}

func containsFold(xs []string, want string) bool {
	for _, x := range xs {
		if strings.EqualFold(strings.TrimSpace(x), want) {
			return true
		}
	}
	return false
}

func isNeMoSALMDecoderArchitecture(arch string) bool {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "nemotron_h", "nemotron_h_moe":
		return true
	default:
		return false
	}
}

func validateNeMoCheckpointID(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("nemo_speech.checkpoint_id пуст")
	}
	if len(id) > 256 {
		return fmt.Errorf("nemo_speech.checkpoint_id слишком длинный")
	}
	for _, r := range id {
		if r == 0 || r < 0x20 || r == 0x7f {
			return fmt.Errorf("nemo_speech.checkpoint_id содержит управляющий символ")
		}
	}
	return nil
}

func normalizeNeMoSALMSpeechModel(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("nemo_speech.speech_model пуст")
	}
	if len(value) > 255 {
		return "", fmt.Errorf("nemo_speech.speech_model слишком длинный")
	}
	for _, r := range value {
		if r == 0 || r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("nemo_speech.speech_model содержит управляющий символ")
		}
	}
	if filepath.IsAbs(value) || strings.Contains(value, "/") || strings.Contains(value, `\`) || strings.Contains(value, ":") {
		return "", fmt.Errorf("NEMOSPEECH_SALM_PATH_UNSUPPORTED_INTEROP: nemo_speech.speech_model должен быть basename без каталогов для совместимости с Lernaxis P16: %q", value)
	}
	if value == "." || value == ".." || strings.HasSuffix(value, ".") || strings.HasSuffix(value, " ") {
		return "", fmt.Errorf("недопустимое nemo_speech.speech_model=%q", value)
	}
	baseNoExt := value
	if i := strings.IndexByte(baseNoExt, '.'); i >= 0 {
		baseNoExt = baseNoExt[:i]
	}
	if isWindowsDeviceName(strings.ToUpper(baseNoExt)) {
		return "", fmt.Errorf("nemo_speech.speech_model использует зарезервированное Windows имя: %q", value)
	}
	return value, nil
}

type neMoSALMEncoderCandidate struct {
	Index        int
	Name         string
	Rel          string
	CheckpointID string
}

func matchNeMoSALMEncoder(speechModel, checkpointID string, candidates []neMoSALMEncoderCandidate) (int, string, string) {
	wanted, err := normalizeNeMoSALMSpeechModel(speechModel)
	if err != nil {
		if strings.Contains(err.Error(), "NEMOSPEECH_SALM_PATH_UNSUPPORTED_INTEROP") {
			return -1, "NEMOSPEECH_SALM_PATH_UNSUPPORTED_INTEROP", err.Error()
		}
		return -1, "NEMOSPEECH_SALM_ENCODER_MISSING", err.Error()
	}
	var nameMatches, exact []neMoSALMEncoderCandidate
	for _, c := range candidates {
		name := c.Name
		if name == "" {
			name = filepath.Base(filepath.FromSlash(c.Rel))
		}
		if !strings.EqualFold(name, wanted) {
			continue
		}
		nameMatches = append(nameMatches, c)
		if c.CheckpointID == checkpointID {
			exact = append(exact, c)
		}
	}
	if len(nameMatches) == 0 {
		return -1, "NEMOSPEECH_SALM_ENCODER_MISSING", "SALM decoder не нашёл указанный nemo_speech.speech_model."
	}
	if len(exact) == 0 {
		return -1, "NEMOSPEECH_SALM_ID", "SALM decoder и найденный speech encoder имеют разные checkpoint_id."
	}
	if len(exact) > 1 {
		return -1, "NEMOSPEECH_SALM_ENCODER_AMBIGUOUS", "Найдено несколько PEE encoder с одинаковым basename и checkpoint_id; однозначный выбор невозможен."
	}
	return exact[0].Index, "", ""
}

func neMoSpeechContractFromGGUF(info *GGUFInfo) (neMoSpeechContract, bool, error) {
	if info == nil {
		return neMoSpeechContract{}, false, nil
	}
	arch := strings.ToLower(strings.TrimSpace(info.Architecture))
	c := neMoSpeechContract{Architecture: arch}

	speechModel := neMoMeta(info, "nemo_speech.speech_model")
	checkpointID := neMoMeta(info, "nemo_speech.checkpoint_id")
	if speechModel != "" || checkpointID != "" {
		if arch == "pee" {
			if speechModel != "" {
				return c, true, fmt.Errorf("PEE encoder не должен содержать nemo_speech.speech_model")
			}
			if err := validateNeMoCheckpointID(checkpointID); err != nil {
				return c, true, err
			}
			c.Kind = neMoSALMEncoder
			c.Variant = "speech-encoder"
			c.CheckpointID = checkpointID
			c.Components = append([]string(nil), info.StringArrays["nemo_speech.components"]...)
			if !containsFold(c.Components, "pee") {
				return c, true, fmt.Errorf("SALM encoder не содержит компонент pee в nemo_speech.components")
			}
			if !ggufHasTensorPrefix(info, "asr.") && !ggufHasTensorPrefix(info, "preprocessor.") && !ggufHasTensorPrefix(info, "fusion.") {
				return c, true, fmt.Errorf("SALM encoder не содержит ожидаемые speech-encoder tensors")
			}
			return c, true, nil
		}
		if !isNeMoSALMDecoderArchitecture(arch) {
			return c, true, fmt.Errorf("NEMOSPEECH_SALM_ARCH_MISMATCH: SALM metadata обнаружены при несовместимой general.architecture=%q", arch)
		}
		if speechModel == "" || checkpointID == "" {
			return c, true, fmt.Errorf("SALM decoder требует одновременно nemo_speech.speech_model и nemo_speech.checkpoint_id")
		}
		if err := validateNeMoCheckpointID(checkpointID); err != nil {
			return c, true, err
		}
		normalizedSpeechModel, err := normalizeNeMoSALMSpeechModel(speechModel)
		if err != nil {
			return c, true, err
		}
		c.Kind = neMoSALMDecoder
		c.Variant = "salm"
		c.SpeechModel = normalizedSpeechModel
		c.CheckpointID = checkpointID
		return c, true, nil
	}

	switch arch {
	case "asr":
		c.Kind = neMoASR
		c.HeadType = strings.ToLower(neMoMeta(info, "asr.head_type"))
		c.SampleRate = neMoMetaUint(info, "asr.preprocessor.sample_rate")
		switch c.HeadType {
		case "ctc":
			if c.SampleRate == 0 || !ggufHasTensorPrefix(info, "encoder.") || !ggufHasTensorPrefix(info, "decoder.") {
				return c, true, fmt.Errorf("NeMo-Speech ASR CTC GGUF неполон: не подтверждены asr metadata/encoder/decoder")
			}
		case "rnnt", "tdt":
			if c.SampleRate == 0 || !hasAllTensorPrefixes(info, "encoder.", "decoder.", "joint.") {
				return c, true, fmt.Errorf("NeMo-Speech ASR %s GGUF неполон: не подтверждены encoder/decoder/joint", strings.ToUpper(c.HeadType))
			}
			if c.HeadType == "tdt" && len(info.NumericArrays["asr.tdt.durations"]) == 0 && neMoMeta(info, "asr.tdt.durations") == "" {
				return c, true, fmt.Errorf("NeMo-Speech TDT GGUF не содержит asr.tdt.durations")
			}
		default:
			return c, true, fmt.Errorf("NeMo-Speech ASR имеет неизвестный asr.head_type=%q", c.HeadType)
		}
		c.Variant = c.HeadType
	case "vad":
		c.Kind, c.Variant = neMoVAD, "silero-vad"
		c.SampleRate = neMoMetaUint(info, "vad.sample_rate")
		if c.SampleRate == 0 || !ggufHasTensorPrefix(info, "encoder.") || !ggufHasTensorPrefix(info, "lstm.") {
			return c, true, fmt.Errorf("NeMo-Speech VAD GGUF неполон: не подтверждены vad metadata/encoder/lstm")
		}
	case "sortformer":
		c.Kind = neMoDiarizer
		c.Variant = firstNonEmpty(strings.ToLower(neMoMeta(info, "sortformer.version")), "sortformer")
		c.SampleRate = neMoMetaUint(info, "sortformer.preprocessor.sample_rate")
		if c.SampleRate == 0 || neMoMetaUint(info, "sortformer.num_speakers") == 0 || !(ggufHasTensorPrefix(info, "encoder.") || ggufHasTensorPrefix(info, "head.") || ggufHasTensorPrefix(info, "encoder_proj.")) {
			return c, true, fmt.Errorf("NeMo-Speech Sortformer GGUF неполон: не подтверждены metadata/tensors")
		}
	case "pnc":
		c.Kind, c.Variant = neMoPnC, "pnc"
		if neMoMetaUint(info, "pnc.hidden_size") == 0 || len(info.StringArrays["pnc.punct.labels"]) == 0 || len(info.StringArrays["pnc.capit.labels"]) == 0 || !ggufHasTensorPrefix(info, "pnc.blk.") {
			return c, true, fmt.Errorf("NeMo-Speech PnC GGUF неполон: не подтверждены pnc metadata/tensors")
		}
	case "magpietts":
		c.Kind, c.Variant = neMoMagpieTTS, "magpietts"
		c.TokenizerProf = strings.ToLower(neMoMeta(info, "magpietts.tokenizer_profile"))
		c.TextVocab = neMoMetaUint(info, "magpietts.text_vocab_size")
		c.FrameStack = neMoMetaUint(info, "magpietts.frame_stacking_factor")
		if neMoMetaUint(info, "magpietts.audio_codebooks") == 0 || neMoMetaUint(info, "magpietts.audio_codebook_size") == 0 || c.TextVocab == 0 || c.FrameStack == 0 || len(info.StringArrays["magpietts.speaker_names"]) == 0 {
			return c, true, fmt.Errorf("NeMo-Speech MagpieTTS GGUF неполон: не подтверждены tokenizer/audio/speaker metadata")
		}
		if c.TokenizerProf == "" {

			return c, true, fmt.Errorf("MagpieTTS GGUF не содержит magpietts.tokenizer_profile; нужна новая конверсия или явный подтверждённый профиль")
		}
	case "nemo-nano-codec":
		c.Kind, c.Variant = neMoNanoCodec, "nano-codec"
		c.SampleRate = neMoMetaUint(info, "nano_codec.sample_rate")
		if c.SampleRate == 0 || neMoMeta(info, "nano_codec.frame_rate") == "" && neMoMetaUint(info, "nano_codec.frame_rate") == 0 || len(info.TensorNames) == 0 {
			return c, true, fmt.Errorf("NeMo NanoCodec GGUF неполон: не подтверждены nano_codec metadata/tensors")
		}
	case "s2s_llm_aux", "eartts_codec", "s2s_eartts_side", "s2s_tts_prompt":
		c.Kind, c.Variant = neMoS2SComponent, arch
	default:
		return neMoSpeechContract{}, false, nil
	}
	return c, true, nil
}

func applyNeMoSpeechGGUFSemantics(c *Component, findings *[]Finding) bool {
	if c == nil || c.GGUF == nil {
		return false
	}
	nc, present, err := neMoSpeechContractFromGGUF(c.GGUF)
	if !present {
		return false
	}
	c.Runtime = NeMoSpeechRuntime
	c.RuntimeOwner = NeMoSpeechRuntime
	c.PipelineFamily = "nemo-speech"
	c.Family = firstNonEmpty(c.GGUF.Name, nc.Architecture)
	if err != nil {
		code := "NEMOSPEECH_GGUF_CONTRACT"
		if strings.Contains(err.Error(), "NEMOSPEECH_SALM_ARCH_MISMATCH") {
			code = "NEMOSPEECH_SALM_ARCH_MISMATCH"
		} else if strings.Contains(err.Error(), "NEMOSPEECH_SALM_PATH_UNSUPPORTED_INTEROP") {
			code = "NEMOSPEECH_SALM_PATH_UNSUPPORTED_INTEROP"
		}
		*findings = append(*findings, Finding{Error, code, err.Error()})
		setRole(c, "unknown", 100, "nemospeech:invalid")
		return true
	}
	switch nc.Kind {
	case neMoASR, neMoMagpieTTS, neMoSALMDecoder:
		setRole(c, RoleMainModel, 100, "nemospeech:main")
	case neMoVAD:
		setRole(c, RoleNeMoVAD, 100, "nemospeech:vad")
	case neMoDiarizer:
		setRole(c, RoleNeMoDiarizer, 100, "nemospeech:diarizer")
	case neMoPnC:
		setRole(c, RoleNeMoPnC, 100, "nemospeech:pnc")
	case neMoNanoCodec:
		setRole(c, RoleNeMoCodec, 100, "nemospeech:codec")
	case neMoSALMEncoder:
		setRole(c, RoleNeMoSpeechEnc, 100, "nemospeech:salm-encoder")
	case neMoS2SComponent:
		setRole(c, RoleNeMoS2S, 100, "nemospeech:s2s-component")
	}
	c.Variant = firstNonEmpty(c.Quant, nc.Variant, "main")
	return true
}

func (a *App) validateNeMoSpeechSingle(an *Analysis) {
	if an == nil || len(an.Components) != 1 {
		return
	}
	c := an.Components[0]
	nc, present, err := neMoSpeechContractFromGGUF(c.GGUF)
	if !present {
		return
	}
	an.Runtime = NeMoSpeechRuntime
	an.Family = firstNonEmpty(c.Family, nc.Architecture)
	if err != nil {
		an.Findings = append(an.Findings, Finding{Error, "NEMOSPEECH_SINGLE_CONTRACT", err.Error()})
		return
	}
	switch nc.Kind {
	case neMoASR:
		an.Kind = "nemo-speech-asr-" + nc.HeadType
		an.Findings = append(an.Findings, Finding{Info, "NEMOSPEECH_ASR_SINGLE", "NeMo-Speech ASR GGUF проверен; одиночная модель запускается напрямую и в .omodel не упаковывается."})
	case neMoDiarizer:
		an.Kind = "nemo-speech-diarization"
		an.Findings = append(an.Findings, Finding{Info, "NEMOSPEECH_DIAR_SINGLE", "NeMo-Speech Sortformer diarization GGUF проверен; упаковка не требуется."})
	case neMoVAD:
		an.Kind = "nemo-speech-vad"
		an.Findings = append(an.Findings, Finding{Info, "NEMOSPEECH_AUX_SINGLE", "NeMo-Speech VAD распознан как самостоятельный sidecar-компонент; это не основной ASR."})
	case neMoPnC:
		an.Kind = "nemo-speech-pnc"
		an.Findings = append(an.Findings, Finding{Info, "NEMOSPEECH_AUX_SINGLE", "NeMo-Speech PnC распознан как самостоятельный postprocessing-компонент."})
	case neMoMagpieTTS:
		an.Kind = "nemo-speech-tts"
		an.Findings = append(an.Findings, Finding{Error, "NEMOSPEECH_TTS_INCOMPLETE", "MagpieTTS распознана, но для запуска требуются совместимый NanoCodec и каталог tokenizer assets."})
	case neMoNanoCodec:
		an.Kind = "nemo-speech-codec"
		an.Findings = append(an.Findings, Finding{Info, "NEMOSPEECH_AUX_SINGLE", "NeMo NanoCodec распознан как codec-компонент TTS, а не самостоятельная TTS-модель."})
	case neMoSALMDecoder:
		an.Kind = "nemo-speech-salm"
		an.Findings = append(an.Findings, Finding{Error, "NEMOSPEECH_SALM_INCOMPLETE", "SALM decoder распознан, но рядом требуется указанный speech encoder с тем же checkpoint_id."})
	case neMoSALMEncoder, neMoS2SComponent:
		an.Kind = "nemo-speech-component"
		an.Findings = append(an.Findings, Finding{Info, "NEMOSPEECH_AUX_SINGLE", "NeMo-Speech компонент распознан; отдельно он не образует полный inference pipeline."})
	}
}

func (a *App) refineNeMoSpeechPackage(an *Analysis, root string) bool {
	if an == nil {
		return false
	}
	if refineNeMoSpeechS2SBundle(an, root) {
		return true
	}

	var salm, magpie, asr, codecs, vad, diar, pnc []int
	present := false
	for i := range an.Components {
		c := &an.Components[i]
		if c.Runtime != NeMoSpeechRuntime && c.RuntimeOwner != NeMoSpeechRuntime {
			continue
		}
		present = true
		nc, ok, err := neMoSpeechContractFromGGUF(c.GGUF)
		if !ok || err != nil {
			continue
		}
		switch nc.Kind {
		case neMoSALMDecoder:
			salm = append(salm, i)
		case neMoMagpieTTS:
			magpie = append(magpie, i)
		case neMoASR:
			asr = append(asr, i)
		case neMoNanoCodec:
			codecs = append(codecs, i)
		case neMoVAD:
			vad = append(vad, i)
		case neMoDiarizer:
			diar = append(diar, i)
		case neMoPnC:
			pnc = append(pnc, i)
		}
	}
	if !present {
		return false
	}

	for i := range an.Components {
		an.Components[i].Selected = false
	}
	an.Runtime = NeMoSpeechRuntime

	switch {
	case len(salm) > 0:
		return refineNeMoSpeechSALM(an, salm)
	case len(magpie) > 0:
		return refineNeMoSpeechTTS(an, root, magpie, codecs)
	case len(asr) > 0:
		return refineNeMoSpeechASR(an, asr, vad, diar, pnc)
	case len(diar) > 0 && len(vad) == 0 && len(pnc) == 0 && len(codecs) == 0:
		idx := chooseBestNeMoVariant(an.Components, diar)
		an.Components[idx].Selected = true
		an.Kind = "nemo-speech-diarization"
		an.Family = an.Components[idx].Family
		an.SuggestedName = safeName(stripExt(an.Components[idx].Name))
		an.Confidence = 100
		an.Findings = append(an.Findings, Finding{Info, "NEMOSPEECH_DIAR_SINGLE", "NeMo-Speech Sortformer diarization подтверждён; одиночный GGUF не требует .omodel."})
		return true
	default:
		an.Kind = "nemo-speech-components"
		an.Findings = append(an.Findings, Finding{Error, "NEMOSPEECH_MAIN_MISSING", "Найдены вспомогательные компоненты NeMo-Speech.cpp, но не найден основной ASR/TTS/SALM pipeline."})
		return true
	}
}

func chooseBestNeMoVariant(cs []Component, idxs []int) int {
	if len(idxs) == 0 {
		return -1
	}
	best := idxs[0]
	for _, idx := range idxs[1:] {
		ra, rb := variantRank(cs[idx].Quant), variantRank(cs[best].Quant)
		if ra > rb || ra == rb && strings.ToLower(cs[idx].Name) < strings.ToLower(cs[best].Name) {
			best = idx
		}
	}
	return best
}

func refineNeMoSpeechASR(an *Analysis, asr, vad, diar, pnc []int) bool {
	mainIdx := chooseBestNeMoVariant(an.Components, asr)
	main := &an.Components[mainIdx]
	main.Selected = true
	main.AlternativeGroup = "nemo-asr-main"
	main.SelectionReason = "наиболее качественный совместимый ASR GGUF"
	for _, idx := range asr {
		if idx != mainIdx {
			an.Components[idx].AlternativeGroup = "nemo-asr-main"
			an.Components[idx].SelectionReason = "альтернативный quant ASR"
		}
	}
	nc, _, _ := neMoSpeechContractFromGGUF(main.GGUF)
	an.Kind = "nemo-speech-asr-" + nc.HeadType
	an.Family = firstNonEmpty(main.Family, "NeMo-Speech ASR")
	an.SuggestedName = safeName(stripExt(main.Name) + "-MAX")
	an.Confidence = 100

	for _, group := range [][]int{vad, diar, pnc} {
		if idx := chooseBestNeMoVariant(an.Components, group); idx >= 0 {
			an.Components[idx].Selected = true
			an.Components[idx].SelectionReason = "совместимый optional NeMo-Speech stage"
		}
	}
	selected := 0
	for _, c := range an.Components {
		if componentIncluded(c) {
			selected++
		}
	}
	if selected == 1 {
		an.Findings = append(an.Findings, Finding{Info, "NEMOSPEECH_ASR_SINGLE", "NeMo-Speech ASR GGUF проверен; без sidecar-компонентов упаковка .omodel не требуется."})
	} else {
		an.Findings = append(an.Findings, Finding{Info, "NEMOSPEECH_ASR_PACKAGE", "NeMo-Speech ASR комплект структурно согласован; optional VAD/diarization/PnC подключаются как отдельные стадии одного пакета."})
	}
	an.Findings = append(an.Findings, Finding{Info, "NEMOSPEECH_BASELINE", "Контракт проверен по NeMo-Speech.cpp commit " + NeMoSpeechValidatedCommit[:8] + "."})
	return true
}

func refineNeMoSpeechSALM(an *Analysis, salm []int) bool {
	decIdx := chooseBestNeMoVariant(an.Components, salm)
	for _, idx := range salm {
		an.Components[idx].AlternativeGroup = "nemo-salm-decoder"
		if idx != decIdx {
			an.Components[idx].Selected = false
			an.Components[idx].SelectionReason = "альтернативный SALM decoder quant; не включается одновременно"
		}
	}
	dec := &an.Components[decIdx]
	nc, _, err := neMoSpeechContractFromGGUF(dec.GGUF)
	if err != nil {
		an.Findings = append(an.Findings, Finding{Error, "NEMOSPEECH_SALM_DECODER", err.Error()})
		return true
	}
	dec.Selected = true
	dec.SelectionReason = "SALM decoder"
	dec.AlternativeGroup = "nemo-salm-decoder"

	var encoderCandidates []neMoSALMEncoderCandidate
	for i := range an.Components {
		c := &an.Components[i]
		ec, present, e := neMoSpeechContractFromGGUF(c.GGUF)
		if !present || e != nil || ec.Kind != neMoSALMEncoder {
			continue
		}
		encoderCandidates = append(encoderCandidates, neMoSALMEncoderCandidate{
			Index: i, Name: c.Name, Rel: filepath.ToSlash(c.Rel), CheckpointID: ec.CheckpointID,
		})
	}
	encIdx, matchCode, matchMessage := matchNeMoSALMEncoder(nc.SpeechModel, nc.CheckpointID, encoderCandidates)
	if encIdx < 0 {
		an.Findings = append(an.Findings, Finding{Error, matchCode, matchMessage})
		return true
	}
	an.Components[encIdx].Selected = true
	an.Components[encIdx].SelectionReason = "speech encoder, привязанный decoder metadata"

	if draftIdx, draftFindings := chooseNeMoSALMDFlash(an.Components, decIdx, nc.CheckpointID); draftIdx >= 0 {
		an.Components[draftIdx].Selected = true
		an.Components[draftIdx].SelectionReason = "optional SALM DFlash2, структурно привязанный к decoder"
		an.Components[draftIdx].AlternativeGroup = "nemo-salm-dflash"
		an.Findings = append(an.Findings, draftFindings...)
		an.Findings = append(an.Findings, Finding{Info, "NEMOSPEECH_SALM_DFLASH", "Optional DFlash2 draft структурно привязан к выбранному SALM decoder и включён в пакет."})
	}

	an.Kind = "nemo-speech-salm"
	an.Family = firstNonEmpty(dec.Family, "NeMo-Speech SALM")
	an.SuggestedName = safeName(stripExt(dec.Name) + "-MAX")
	an.Confidence = 100
	an.Findings = append(an.Findings,
		Finding{Info, "NEMOSPEECH_SALM_PACKAGE", "SALM комплект структурно согласован: decoder + привязанный speech encoder; checkpoint identity совпадает."},
		Finding{Info, "NEMOSPEECH_BASELINE", "Контракт проверен по NeMo-Speech.cpp commit " + NeMoSpeechValidatedCommit[:8] + "."},
	)
	return true
}

func chooseNeMoSALMDFlash(cs []Component, mainIdx int, checkpointID string) (int, []Finding) {
	if mainIdx < 0 || mainIdx >= len(cs) {
		return -1, nil
	}
	main := cs[mainIdx]
	best, bestScore := -1, -1<<30
	var bestFindings []Finding
	for i := range cs {
		if i == mainIdx {
			continue
		}
		draft := cs[i]
		if draft.GGUF == nil || !isDraftRole(draft.Role) || draft.SpeculativeType != "draft-dflash" {
			continue
		}
		if id := neMoMeta(draft.GGUF, "nemo_speech.checkpoint_id"); id != "" && checkpointID != "" && id != checkpointID {
			continue
		}

		tmp := draft
		binding, source, findings := evaluateSpeculativeBinding(main, tmp)
		tmp.SpeculativeTargetBinding = binding
		tmp.SpeculativeBindingSource = source
		findings = append(findings, applySpeculativeTargetTopology(main, &tmp)...)
		target := checkSpeculativeTargetContract(main, tmp)
		findings = append(findings, target.Findings...)
		cross := checkSpeculativeCrossModelBinding(main, tmp)
		findings = append(findings, cross.Findings...)
		protocol := checkSpeculativeProtocolContract(tmp)
		findings = append(findings, protocol.Findings...)
		if hasErrors(findings) || target.State == "invalid" || cross.State == "invalid" || protocol.State == "invalid" {
			continue
		}

		if target.State != "verified" || tmp.SpeculativeTargetTopology != "verified" {
			continue
		}
		score := speculativeTargetScore(main, tmp)
		if protocol.State == "verified" {
			score += 250
		}
		if cross.State == "verified" {
			score += 200
		}
		if score > bestScore {
			best, bestScore = i, score
			bestFindings = findings
		}
	}
	return best, bestFindings
}

func refineNeMoSpeechTTS(an *Analysis, root string, magpie, codecs []int) bool {
	mainIdx := chooseBestNeMoVariant(an.Components, magpie)
	codecIdx := chooseBestNeMoVariant(an.Components, codecs)
	if codecIdx < 0 {
		an.Findings = append(an.Findings, Finding{Error, "NEMOSPEECH_TTS_CODEC_MISSING", "Для MagpieTTS не найден NeMo NanoCodec GGUF."})
		return true
	}
	main := &an.Components[mainIdx]
	nc, _, err := neMoSpeechContractFromGGUF(main.GGUF)
	if err != nil {
		an.Findings = append(an.Findings, Finding{Error, "NEMOSPEECH_TTS_MAIN", err.Error()})
		return true
	}

	tokenizerRoot := ""
	tokenizerConfigFound := false
	for i := range an.Components {
		c := &an.Components[i]

		if strings.EqualFold(filepath.Base(c.Rel), "model_config.yaml") {
			tokenizerConfigFound = true
			tokenizerRoot = filepath.ToSlash(filepath.Dir(c.Rel))
			if tokenizerRoot == "." {
				tokenizerRoot = ""
			}
			break
		}
	}
	if !tokenizerConfigFound {
		an.Findings = append(an.Findings, Finding{Error, "NEMOSPEECH_TTS_TOKENIZER_MISSING", "Для MagpieTTS не найден model_config.yaml, который требует нативный tokenizer loader NeMo-Speech.cpp."})
		return true
	}

	main.Selected = true
	main.SelectionReason = "MagpieTTS token generator"
	an.Components[codecIdx].Selected = true
	an.Components[codecIdx].SelectionReason = "NeMo NanoCodec decoder"
	resourceCount := 0
	for i := range an.Components {
		c := &an.Components[i]
		rel := filepath.ToSlash(c.Rel)
		dir := filepath.ToSlash(filepath.Dir(rel))
		if dir == "." {
			dir = ""
		}
		if tokenizerRoot != "" && dir != tokenizerRoot && !strings.HasPrefix(dir, tokenizerRoot+"/") {
			continue
		}
		if tokenizerRoot == "" && dir != "" {
			continue
		}
		if c.Format == "gguf" || c.Format == "pytorch" || c.Format == "safetensors" || c.Ext == ".ckpt" || c.Ext == ".bin" || c.Ext == ".nemo" {
			continue
		}
		ext := strings.ToLower(c.Ext)
		allowed := map[string]bool{".json": true, ".yml": true, ".yaml": true, ".txt": true, ".model": true, ".vocab": true, ".dict": true, ".tsv": true, ".csv": true, ".npz": true, ".npy": true, ".jinja": true}
		if !allowed[ext] {
			continue
		}
		c.Selected = true
		setRole(c, RoleNeMoTokenizer, 100, "nemospeech:tts-tokenizer-assets")
		c.Runtime = NeMoSpeechRuntime
		c.RuntimeOwner = NeMoSpeechRuntime
		c.SelectionReason = "Magpie tokenizer asset"
		resourceCount++
	}
	if resourceCount == 0 {
		an.Findings = append(an.Findings, Finding{Error, "NEMOSPEECH_TTS_TOKENIZER_EMPTY", "Каталог tokenizer assets найден, но не содержит допустимых runtime-ресурсов."})
		return true
	}

	if nc.TokenizerProf != "v2602" && nc.TokenizerProf != "v2607" {
		an.Findings = append(an.Findings, Finding{Error, "NEMOSPEECH_TTS_TOKENIZER_PROFILE", fmt.Sprintf("MagpieTTS tokenizer profile %q не входит в поддерживаемые v2602/v2607.", nc.TokenizerProf)})
		return true
	}
	configPath := filepath.Join(root, filepath.FromSlash(tokenizerRoot), "model_config.yaml")
	rawConfig, readErr := os.ReadFile(configPath)
	if readErr != nil {
		an.Findings = append(an.Findings, Finding{Error, "NEMOSPEECH_TTS_TOKENIZER_PROFILE", "Не удалось прочитать model_config.yaml: " + readErr.Error()})
		return true
	}
	assetRoot := filepath.Join(root, filepath.FromSlash(tokenizerRoot))
	assetExists := func(rel string) bool {
		st, e := os.Stat(filepath.Join(assetRoot, filepath.FromSlash(rel)))
		return e == nil && st.Mode().IsRegular()
	}
	if e := validateMagpieTokenizerContract(rawConfig, nc.TokenizerProf, nc.TextVocab, nc.FrameStack, assetExists); e != nil {
		an.Findings = append(an.Findings, Finding{Error, "NEMOSPEECH_TTS_TOKENIZER_PROFILE", e.Error()})
		return true
	}

	an.Kind = "nemo-speech-tts-magpie"
	an.Family = "MagpieTTS " + nc.TokenizerProf
	an.SuggestedName = safeName(stripExt(main.Name) + "-MAX")
	an.Confidence = 100
	an.Findings = append(an.Findings,
		Finding{Info, "NEMOSPEECH_TTS_PACKAGE", "MagpieTTS комплект структурно согласован: token generator + NanoCodec + tokenizer assets."},
		Finding{Info, "NEMOSPEECH_BASELINE", "Контракт проверен по NeMo-Speech.cpp commit " + NeMoSpeechValidatedCommit[:8] + "."},
	)
	_ = root
	return true
}

var neMoS2SRuntimeArtifacts = []string{
	"perception.gguf",
	"llm_aux.gguf",
	"codec.gguf",
	"eartts_vllm/eartts_gemma3.gguf",
	"eartts_vllm/eartts_side.gguf",
	"eartts_vllm/tts_prompt.gguf",
	"nano-v2-vllm/nano-v2-llm.gguf",
	"rnnt_tokenizer/vocab.json",
}

type neMoS2SManifest struct {
	Schema       int                                `json:"schema"`
	Architecture string                             `json:"architecture"`
	Profile      string                             `json:"profile"`
	Artifacts    map[string]neMoS2SManifestArtifact `json:"artifacts"`
}

type neMoS2SManifestArtifact struct {
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type neMoS2SGGUFContract struct {
	Arch     string
	Tensors  []string
	Metadata []string
}

var neMoS2SGGUFContracts = map[string]neMoS2SGGUFContract{
	"perception.gguf":                {Arch: "asr", Tensors: []string{"proj.weight", "decoder.prediction.embed.weight"}},
	"llm_aux.gguf":                   {Arch: "s2s_llm_aux", Tensors: []string{"function_head.weight", "embed_tokens.weight"}, Metadata: []string{"s2s_llm_aux.user_channel_weight", "s2s_llm_aux.text_channel_weight", "s2s_llm_aux.function_channel_weight"}},
	"codec.gguf":                     {Arch: "eartts_codec", Tensors: []string{"enc.proj_in.weight", "dec.proj_out.weight", "rvq.cb0.mus"}},
	"eartts_vllm/eartts_gemma3.gguf": {Arch: "gemma3", Tensors: []string{"token_embd.weight", "output_norm.weight"}, Metadata: []string{"gemma3.attention.scale"}},
	"eartts_vllm/eartts_side.gguf":   {Arch: "s2s_eartts_side", Tensors: []string{"bos_emb", "sampler.rvq_embs"}, Metadata: []string{"s2s_eartts_side.guidance_scale"}},
	"eartts_vllm/tts_prompt.gguf":    {Arch: "s2s_tts_prompt", Tensors: []string{"tts_prompt.code", "tts_prompt.subword_ids"}},
	"nano-v2-vllm/nano-v2-llm.gguf":  {Arch: "nemotron_h", Tensors: []string{"token_embd.weight", "output.weight"}},
}

func componentByRel(an *Analysis, rel string) (int, *Component) {
	want := strings.ToLower(filepath.ToSlash(rel))
	for i := range an.Components {
		if strings.ToLower(filepath.ToSlash(an.Components[i].Rel)) == want {
			return i, &an.Components[i]
		}
	}
	return -1, nil
}

func parseNeMoS2SManifestBytes(raw []byte) (*neMoS2SManifest, error) {
	var m neMoS2SManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if m.Schema != 1 || !strings.EqualFold(m.Architecture, "s2s") {
		return nil, fmt.Errorf("S2S manifest ожидает schema=1, architecture=s2s")
	}
	if len(m.Artifacts) == 0 {
		return nil, fmt.Errorf("S2S manifest не содержит artifacts")
	}
	return &m, nil
}

func validateNeMoS2SGGUF(rel string, c *Component) error {
	spec, ok := neMoS2SGGUFContracts[rel]
	if !ok {
		return nil
	}
	if c == nil || c.GGUF == nil {
		return fmt.Errorf("%s: ожидается GGUF", rel)
	}
	if !strings.EqualFold(strings.TrimSpace(c.GGUF.Architecture), spec.Arch) {
		return fmt.Errorf("%s: architecture=%q, ожидается %q", rel, c.GGUF.Architecture, spec.Arch)
	}
	names := map[string]bool{}
	for _, n := range c.GGUF.TensorNames {
		names[n] = true
	}
	for _, n := range spec.Tensors {
		if !names[n] {
			return fmt.Errorf("%s: отсутствует обязательный tensor %s", rel, n)
		}
	}
	for _, k := range spec.Metadata {
		if strings.TrimSpace(c.GGUF.Metadata[k]) == "" {
			return fmt.Errorf("%s: отсутствует обязательная metadata %s", rel, k)
		}
	}
	return nil
}

func refineNeMoSpeechS2SBundle(an *Analysis, root string) bool {
	_, manifestComp := componentByRel(an, "manifest.json")
	if manifestComp == nil || strings.TrimSpace(manifestComp.TextSample) == "" {
		return false
	}
	m, err := parseNeMoS2SManifestBytes([]byte(manifestComp.TextSample))
	if err != nil {

		return false
	}
	for _, rel := range neMoS2SRuntimeArtifacts {
		if _, c := componentByRel(an, rel); c == nil {
			an.Runtime = NeMoSpeechRuntime
			an.Kind = "nemo-speech-s2s"
			an.Findings = append(an.Findings, Finding{Error, "NEMOSPEECH_S2S_MISSING", "VoiceChat/S2S комплект неполон: отсутствует " + rel})
			return true
		}
	}

	for _, rel := range neMoS2SRuntimeArtifacts {
		_, c := componentByRel(an, rel)
		if spec, ok := neMoS2SGGUFContracts[rel]; ok {
			_ = spec
			if err := validateNeMoS2SGGUF(rel, c); err != nil {
				an.Runtime = NeMoSpeechRuntime
				an.Kind = "nemo-speech-s2s"
				an.Findings = append(an.Findings, Finding{Error, "NEMOSPEECH_S2S_CONTRACT", err.Error()})
				return true
			}
		}
		art, ok := m.Artifacts[rel]
		if !ok || art.Bytes <= 0 || !sha256LowerRE.MatchString(strings.ToLower(art.SHA256)) {
			an.Runtime = NeMoSpeechRuntime
			an.Kind = "nemo-speech-s2s"
			an.Findings = append(an.Findings, Finding{Error, "NEMOSPEECH_S2S_MANIFEST", "S2S manifest не содержит корректный artifact contract для " + rel})
			return true
		}
		if c.Size != art.Bytes {
			an.Runtime = NeMoSpeechRuntime
			an.Kind = "nemo-speech-s2s"
			an.Findings = append(an.Findings, Finding{Error, "NEMOSPEECH_S2S_SIZE", rel + ": размер не совпадает с manifest.json"})
			return true
		}
		got, e := hashWholeFile(c.Path)
		if e != nil || !strings.EqualFold(got, art.SHA256) {
			an.Runtime = NeMoSpeechRuntime
			an.Kind = "nemo-speech-s2s"
			an.Findings = append(an.Findings, Finding{Error, "NEMOSPEECH_S2S_HASH", rel + ": SHA-256 не совпадает с manifest.json"})
			return true
		}
	}

	for i := range an.Components {
		an.Components[i].Selected = false
	}
	for _, rel := range neMoS2SRuntimeArtifacts {
		_, c := componentByRel(an, rel)
		c.Selected = true
		c.Runtime = NeMoSpeechRuntime
		c.RuntimeOwner = NeMoSpeechRuntime
		c.PipelineFamily = "nemo-speech-s2s"
		switch rel {
		case "perception.gguf":
			setRole(c, RoleAudioEncoder, 100, "nemospeech:s2s-perception")
		case "codec.gguf":
			setRole(c, RoleNeMoCodec, 100, "nemospeech:s2s-codec")
		case "rnnt_tokenizer/vocab.json":
			setRole(c, RoleNeMoTokenizer, 100, "nemospeech:s2s-tokenizer")
		default:
			setRole(c, RoleNeMoS2S, 100, "nemospeech:s2s-component")
		}
	}
	manifestComp.Selected = true
	manifestComp.Runtime = NeMoSpeechRuntime
	manifestComp.RuntimeOwner = NeMoSpeechRuntime
	setRole(manifestComp, RoleNeMoManifest, 100, "nemospeech:s2s-manifest")

	an.Runtime = NeMoSpeechRuntime
	an.Kind = "nemo-speech-s2s"
	an.Family = "NVIDIA Nemotron Labs VoiceChat"
	an.SuggestedName = safeName(filepath.Base(root) + "-MAX")
	an.Confidence = 100
	an.Findings = append(an.Findings,
		Finding{Info, "NEMOSPEECH_S2S_PACKAGE", "NeMo-Speech VoiceChat/S2S bundle структурно согласован по manifest.json и component contracts."},
		Finding{Info, "NEMOSPEECH_BASELINE", "Контракт проверен по NeMo-Speech.cpp commit " + NeMoSpeechValidatedCommit[:8] + "."},
	)
	return true
}

func readZipStoredEntry(container io.ReaderAt, containerSize int64, z *zip.File) ([]byte, error) {
	if z == nil || z.Method != zip.Store {
		return nil, fmt.Errorf("entry отсутствует или не STORE")
	}
	off, err := z.DataOffset()
	if err != nil {
		return nil, err
	}
	end := off + int64(z.UncompressedSize64)
	if off < 0 || end < off || end > containerSize {
		return nil, fmt.Errorf("entry range выходит за контейнер")
	}
	if z.UncompressedSize64 > 16<<20 {
		return nil, fmt.Errorf("entry слишком велик для metadata read")
	}
	return io.ReadAll(io.NewSectionReader(container, off, int64(z.UncompressedSize64)))
}

func parseGGUFZipEntry(container io.ReaderAt, containerSize int64, z *zip.File) (*GGUFInfo, error) {
	if z == nil || z.Method != zip.Store {
		return nil, fmt.Errorf("GGUF entry отсутствует или не STORE")
	}
	off, err := z.DataOffset()
	if err != nil {
		return nil, err
	}
	end := off + int64(z.UncompressedSize64)
	if off < 0 || end < off || end > containerSize {
		return nil, fmt.Errorf("GGUF entry range выходит за контейнер")
	}
	return parseGGUFSeekable(io.NewSectionReader(container, off, int64(z.UncompressedSize64)), z.UncompressedSize64)
}

func verifyNeMoSpeechCPPReplay(r *OModelReplayReport, pm *format1Manifest, entries map[string]*zip.File, container io.ReaderAt, containerSize int64) {
	if r == nil || pm == nil || pm.KV["runtime"] != NeMoSpeechRuntime {
		return
	}
	// S2S is identified by its preserved manifest payload.
	var s2sManifestPayload *format1Payload
	for i := range pm.Payloads {
		if strings.EqualFold(pm.Payloads[i].Role, "manifest") && strings.HasSuffix(strings.ToLower(pm.Payloads[i].Path), "/manifest.json") {
			s2sManifestPayload = &pm.Payloads[i]
			break
		}
	}
	if s2sManifestPayload != nil {
		z := entries[strings.ToLower(s2sManifestPayload.Path)]
		raw, e := readZipStoredEntry(container, containerSize, z)
		if e != nil {
			r.addFinding(Error, "NEMOSPEECH_REPLAY_S2S_MANIFEST", e.Error())
			return
		}
		m, e := parseNeMoS2SManifestBytes(raw)
		if e != nil {
			r.addFinding(Error, "NEMOSPEECH_REPLAY_S2S_MANIFEST", e.Error())
			return
		}
		for _, rel := range neMoS2SRuntimeArtifacts {
			var p *format1Payload
			suffix := "/" + strings.ToLower(filepath.ToSlash(rel))
			for i := range pm.Payloads {
				lp := strings.ToLower(pm.Payloads[i].Path)
				if strings.HasSuffix(lp, suffix) {
					p = &pm.Payloads[i]
					break
				}
			}
			if p == nil {
				r.addFinding(Error, "NEMOSPEECH_REPLAY_S2S_MISSING", "S2S payload отсутствует: "+rel)
				continue
			}
			art, ok := m.Artifacts[rel]
			if !ok || art.Bytes != p.Size || !strings.EqualFold(art.SHA256, p.SHA256) {
				r.addFinding(Error, "NEMOSPEECH_REPLAY_S2S_MANIFEST", "S2S manifest contract не совпадает с .omodel payload: "+rel)
				continue
			}
			if _, ok := neMoS2SGGUFContracts[rel]; ok {
				info, e := parseGGUFZipEntry(container, containerSize, entries[strings.ToLower(p.Path)])
				if e != nil {
					r.addFinding(Error, "NEMOSPEECH_REPLAY_S2S_GGUF", rel+": "+e.Error())
					continue
				}
				tmp := Component{GGUF: info}
				if e := validateNeMoS2SGGUF(rel, &tmp); e != nil {
					r.addFinding(Error, "NEMOSPEECH_REPLAY_S2S_CONTRACT", e.Error())
				}
			}
		}
		if !hasErrors(r.Findings) {
			r.addFinding(Info, "NEMOSPEECH_REPLAY", "NeMo-Speech VoiceChat/S2S package contract структурно подтверждён повторно.")
		}
		return
	}

	var main neMoSpeechContract
	var mainInfo *GGUFInfo
	mainFound := false
	var salmDrafts []Component
	var salmEncoderCandidates []neMoSALMEncoderCandidate
	counts := map[string]int{}
	for _, p := range pm.Payloads {
		if !strings.HasSuffix(strings.ToLower(p.Name), ".gguf") {
			if p.Role == "tokenizer" || p.Role == "config" {
				counts[p.Role]++
			}
			continue
		}
		info, e := parseGGUFZipEntry(container, containerSize, entries[strings.ToLower(p.Path)])
		if e != nil {
			r.addFinding(Error, "NEMOSPEECH_REPLAY_GGUF", p.Path+": "+e.Error())
			continue
		}
		nc, present, e := neMoSpeechContractFromGGUF(info)
		if !present || e != nil {

			if e == nil && p.Role == "draft" {
				kind := ggufSpeculativeKind(info, p.Name)
				if kind == "draft-dflash" {
					salmDrafts = append(salmDrafts, Component{Name: p.Name, Role: RoleDFlashDraft, Runtime: "llama.cpp", GGUF: info, SpeculativeType: kind, SpeculativeVocabPolicy: ggufSpeculativeVocabPolicy(info, kind)})
					counts[p.Role]++
					continue
				}
			}
			if e == nil {
				e = fmt.Errorf("не подтверждён NeMo-Speech GGUF contract")
			}
			r.addFinding(Error, "NEMOSPEECH_REPLAY_CONTRACT", p.Path+": "+e.Error())
			continue
		}
		counts[p.Role]++
		switch p.Role {
		case "model":
			if nc.Kind != neMoASR && nc.Kind != neMoMagpieTTS && nc.Kind != neMoSALMDecoder {
				r.addFinding(Error, "NEMOSPEECH_REPLAY_ROLE", p.Path+": role=model не соответствует компоненту")
			} else {
				main, mainInfo, mainFound = nc, info, true
			}
		case "encoder":
			if nc.Kind == neMoSALMEncoder {
				salmEncoderCandidates = append(salmEncoderCandidates, neMoSALMEncoderCandidate{
					Index: p.Index, Name: p.Name, Rel: strings.TrimPrefix(filepath.ToSlash(p.Path), "payload/"), CheckpointID: nc.CheckpointID,
				})
			} else {
				r.addFinding(Error, "NEMOSPEECH_REPLAY_ROLE", p.Path+": role=encoder не соответствует PEE speech encoder")
			}
		case "codec":
			if nc.Kind != neMoNanoCodec {
				r.addFinding(Error, "NEMOSPEECH_REPLAY_ROLE", p.Path+": role=codec не соответствует NanoCodec")
			}
		case "vad":
			if nc.Kind != neMoVAD {
				r.addFinding(Error, "NEMOSPEECH_REPLAY_ROLE", p.Path+": role=vad не соответствует VAD")
			}
		case "diarizer":
			if nc.Kind != neMoDiarizer {
				r.addFinding(Error, "NEMOSPEECH_REPLAY_ROLE", p.Path+": role=diarizer не соответствует Sortformer")
			}
		case "pnc":
			if nc.Kind != neMoPnC {
				r.addFinding(Error, "NEMOSPEECH_REPLAY_ROLE", p.Path+": role=pnc не соответствует PnC")
			}
		}
	}
	if !mainFound {
		r.addFinding(Error, "NEMOSPEECH_REPLAY_MAIN", "В NeMo-Speech .omodel не найден основной ASR/TTS/SALM model payload.")
		return
	}
	switch main.Kind {
	case neMoMagpieTTS:
		if counts["codec"] != 1 || counts["tokenizer"] == 0 {
			r.addFinding(Error, "NEMOSPEECH_REPLAY_TTS_LAYOUT", "MagpieTTS package требует один NanoCodec и tokenizer assets.")
		}
		var cfgPayload *format1Payload
		for i := range pm.Payloads {
			p := &pm.Payloads[i]
			if (p.Role == "tokenizer" || p.Role == "config") && (strings.EqualFold(filepath.Base(p.Path), "model_config.yaml") || strings.EqualFold(filepath.Base(p.Path), "model_config.yml")) {
				cfgPayload = p
				break
			}
		}
		if cfgPayload == nil {
			r.addFinding(Error, "NEMOSPEECH_REPLAY_TTS_PROFILE", "MagpieTTS package не содержит model_config.yaml.")
		} else {
			raw, e := readZipStoredEntry(container, containerSize, entries[strings.ToLower(cfgPayload.Path)])
			if e != nil {
				r.addFinding(Error, "NEMOSPEECH_REPLAY_TTS_PROFILE", e.Error())
			} else {
				rootPath := filepath.ToSlash(filepath.Dir(cfgPayload.Path))
				if rootPath == "." {
					rootPath = ""
				}
				exists := func(rel string) bool {
					want := filepath.ToSlash(filepath.Join(rootPath, filepath.FromSlash(rel)))
					_, ok := entries[strings.ToLower(want)]
					return ok
				}
				if e := validateMagpieTokenizerContract(raw, main.TokenizerProf, main.TextVocab, main.FrameStack, exists); e != nil {
					r.addFinding(Error, "NEMOSPEECH_REPLAY_TTS_PROFILE", e.Error())
				}
			}
		}
	case neMoSALMDecoder:
		if _, code, msg := matchNeMoSALMEncoder(main.SpeechModel, main.CheckpointID, salmEncoderCandidates); code != "" {
			r.addFinding(Error, code, msg)
		}
		if len(salmDrafts) > 1 {
			r.addFinding(Error, "NEMOSPEECH_REPLAY_SALM_DFLASH", "SALM package содержит более одного active DFlash draft.")
		} else if len(salmDrafts) == 1 && mainInfo != nil {
			mainComp := Component{Name: "SALM decoder", Role: RoleMainModel, Runtime: NeMoSpeechRuntime, GGUF: mainInfo}
			draft := salmDrafts[0]
			tmp := draft
			findings := applySpeculativeTargetTopology(mainComp, &tmp)
			target := checkSpeculativeTargetContract(mainComp, tmp)
			findings = append(findings, target.Findings...)
			cross := checkSpeculativeCrossModelBinding(mainComp, tmp)
			findings = append(findings, cross.Findings...)
			protocol := checkSpeculativeProtocolContract(tmp)
			findings = append(findings, protocol.Findings...)
			if hasErrors(findings) || target.State != "verified" || tmp.SpeculativeTargetTopology != "verified" || protocol.State == "invalid" {
				r.addFinding(Error, "NEMOSPEECH_REPLAY_SALM_DFLASH", "SALM DFlash draft не подтверждён относительно decoder.")
			}
		}
	}
	if !hasErrors(r.Findings) {
		r.addFinding(Info, "NEMOSPEECH_REPLAY", "NeMo-Speech.cpp package contract структурно подтверждён повторно.")
	}
}

type magpieTokenizerProfileSpec struct {
	ID             string
	NemoVersion    string
	TextVocab      uint64
	FrameStack     uint64
	Order          []string
	RequirePhoneme map[string]bool
}

var magpieTokenizerProfiles = map[string]magpieTokenizerProfileSpec{
	"v2602": {
		ID: "v2602", NemoVersion: "2.6.0rc0", TextVocab: 2362, FrameStack: 1,
		Order:          []string{"english_phoneme", "spanish_phoneme", "german_phoneme", "mandarin_phoneme", "japanese_phoneme", "french_chartokenizer", "hindi_chartokenizer", "italian_phoneme", "vietnamese_phoneme", "text_ce_tokenizer"},
		RequirePhoneme: map[string]bool{"english_phoneme": true, "spanish_phoneme": true, "german_phoneme": true, "mandarin_phoneme": true},
	},
	"v2607": {
		ID: "v2607", NemoVersion: "2.8.0rc0", TextVocab: 3359, FrameStack: 2,
		Order:          []string{"english_phoneme", "text_ce_tokenizer", "spanish_phoneme", "german_phoneme", "mandarin_phoneme", "japanese_phoneme", "portuguese_Brazilian_phoneme", "hindi_phoneme", "arabic_AE_chartokenizer", "arabic_SA_chartokenizer", "arabic_MSA_chartokenizer", "french_chartokenizer", "italian_chartokenizer", "vietnamese_chartokenizer", "korean_chartokenizer"},
		RequirePhoneme: map[string]bool{"english_phoneme": true, "spanish_phoneme": true, "german_phoneme": true, "mandarin_phoneme": true, "portuguese_Brazilian_phoneme": true, "hindi_phoneme": true},
	},
}

type magpieTokenizerConfig struct {
	NemoVersion string
	Order       []string
	Blocks      map[string]map[string]string
}

func parseMagpieTokenizerConfig(raw []byte) (magpieTokenizerConfig, error) {
	cfg := magpieTokenizerConfig{Blocks: map[string]map[string]string{}}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	active := false
	current := ""
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent == 0 {
			if strings.HasPrefix(line, "nemo_version:") {
				cfg.NemoVersion = yamlScalar(strings.TrimSpace(strings.TrimPrefix(line, "nemo_version:")))
			}
			if line == "text_tokenizers:" {
				active = true
				current = ""
				continue
			}
			if active {
				active = false
				current = ""
			}
		}
		if !active {
			continue
		}
		if indent == 2 && strings.HasSuffix(trimmed, ":") {
			current = strings.TrimSuffix(trimmed, ":")
			cfg.Order = append(cfg.Order, current)
			cfg.Blocks[current] = map[string]string{}
			continue
		}
		if current != "" && indent >= 4 {
			if i := strings.IndexByte(trimmed, ':'); i > 0 {
				key := strings.TrimSpace(trimmed[:i])
				value := yamlScalar(strings.TrimSpace(trimmed[i+1:]))
				if key != "" && value != "" {
					cfg.Blocks[current][key] = value
				}
			}
		}
	}
	if cfg.NemoVersion == "" || len(cfg.Order) == 0 {
		return cfg, fmt.Errorf("model_config.yaml не содержит распознаваемый nemo_version/text_tokenizers layout")
	}
	return cfg, nil
}

func yamlScalar(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && ((v[0] == '\'' && v[len(v)-1] == '\'') || (v[0] == '"' && v[len(v)-1] == '"')) {
		v = v[1 : len(v)-1]
	}
	return strings.TrimSpace(v)
}

func safeMagpieTokenizerAssetPath(asset string) (string, error) {
	asset = filepath.ToSlash(strings.TrimSpace(asset))
	if asset == "" {
		return "", fmt.Errorf("пустой путь tokenizer asset")
	}
	if strings.ContainsRune(asset, '\x00') || strings.HasPrefix(asset, "/") || strings.Contains(asset, "\\") {
		return "", fmt.Errorf("недопустимый путь tokenizer asset %q", asset)
	}

	if len(asset) >= 2 && ((asset[0] >= 'A' && asset[0] <= 'Z') || (asset[0] >= 'a' && asset[0] <= 'z')) && asset[1] == ':' {
		return "", fmt.Errorf("абсолютный путь tokenizer asset запрещён: %q", asset)
	}
	parts := strings.Split(asset, "/")
	clean := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			return "", fmt.Errorf("выход за каталог tokenizer запрещён: %q", asset)
		}
		clean = append(clean, part)
	}
	if len(clean) == 0 {
		return "", fmt.Errorf("пустой путь tokenizer asset")
	}
	return strings.Join(clean, "/"), nil
}

func validateMagpieTokenizerContract(raw []byte, profile string, textVocab, frameStack uint64, assetExists func(string) bool) error {
	spec, ok := magpieTokenizerProfiles[strings.ToLower(strings.TrimSpace(profile))]
	if !ok {
		return fmt.Errorf("неизвестный Magpie tokenizer profile %q", profile)
	}
	if textVocab != spec.TextVocab || frameStack != spec.FrameStack {
		return fmt.Errorf("Magpie profile %s не совпадает с GGUF dimensions", spec.ID)
	}
	cfg, err := parseMagpieTokenizerConfig(raw)
	if err != nil {
		return err
	}
	if cfg.NemoVersion != spec.NemoVersion {
		return fmt.Errorf("Magpie profile %s требует nemo_version=%s, найдено %s", spec.ID, spec.NemoVersion, cfg.NemoVersion)
	}
	if len(cfg.Order) != len(spec.Order) {
		return fmt.Errorf("Magpie profile %s имеет другой набор text_tokenizers", spec.ID)
	}
	for i := range spec.Order {
		if cfg.Order[i] != spec.Order[i] {
			return fmt.Errorf("Magpie profile %s: порядок text_tokenizers не совпадает", spec.ID)
		}
	}
	for name, required := range spec.RequirePhoneme {
		if !required {
			continue
		}
		block := cfg.Blocks[name]
		asset := strings.TrimPrefix(strings.TrimSpace(block["phoneme_dict"]), "nemo:")
		if asset == "" {
			return fmt.Errorf("Magpie profile %s: %s не содержит phoneme_dict", spec.ID, name)
		}
		safeAsset, e := safeMagpieTokenizerAssetPath(asset)
		if e != nil {
			return fmt.Errorf("Magpie profile %s: %s phoneme_dict: %w", spec.ID, name, e)
		}
		if assetExists == nil || !assetExists(safeAsset) {
			return fmt.Errorf("Magpie profile %s: отсутствует tokenizer asset %s", spec.ID, safeAsset)
		}
	}
	for _, block := range cfg.Blocks {
		for _, key := range []string{"phoneme_dict", "heteronyms"} {
			asset := strings.TrimPrefix(strings.TrimSpace(block[key]), "nemo:")
			if asset == "" {
				continue
			}
			safeAsset, e := safeMagpieTokenizerAssetPath(asset)
			if e != nil {
				return fmt.Errorf("Magpie tokenizer %s: %w", key, e)
			}
			if assetExists == nil || !assetExists(safeAsset) {
				return fmt.Errorf("Magpie tokenizer ссылается на отсутствующий asset %s", safeAsset)
			}
		}
	}
	return nil
}
