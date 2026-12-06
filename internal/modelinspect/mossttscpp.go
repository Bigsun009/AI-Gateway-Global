// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"archive/zip"
	"fmt"
	"io"
	"sort"
	"strings"
)

const (
	MossTTSRuntime         = "moss-tts.cpp"
	MossTTSValidatedCommit = "ee722b8e9205ee9b1b1c398a4e87e4e393e9be41"
	RoleMossCodec          = "moss-codec"
	RoleMossTokenizer      = "moss-tokenizer"
)

type mossTTSGGUFKind int

const (
	mossTTSUnknown mossTTSGGUFKind = iota
	mossTTSMain
	mossTTSCodec
	mossTTSTokenizer
)

type mossTTSContract struct {
	Kind          mossTTSGGUFKind
	Architecture  string
	Variant       string
	SampleRate    uint64
	Channels      uint64
	Codebooks     uint64
	CodecMin      uint64
	CodecExact    uint64
	TokenizerKind string
	Stereo        bool
}

func mossTTSContractFromGGUF(info *GGUFInfo) (mossTTSContract, bool, error) {
	if info == nil {
		return mossTTSContract{}, false, nil
	}
	arch := strings.ToLower(strings.TrimSpace(info.Architecture))
	c := mossTTSContract{Architecture: arch}
	switch arch {
	case "moss-tts-delay":
		c.Kind, c.Variant = mossTTSMain, "delay"
		c.SampleRate, _ = ggufMetaUintExact(info, "moss.de.sample_rate")
		c.Codebooks, _ = ggufMetaUintExact(info, "moss.de.n_vq")
		c.CodecExact = c.Codebooks
		c.TokenizerKind = "qwen2-bbpe"
		if c.SampleRate == 0 || c.Codebooks == 0 || !ggufHasTensorPrefix(info, "qwen3.blk.") || !ggufHasTensorPrefix(info, "de.") {
			return c, true, fmt.Errorf("moss-tts.cpp Delay GGUF неполон: не подтверждены qwen3/de tensors или moss.de metadata")
		}
	case "moss-tts-local":
		c.Kind, c.Variant = mossTTSMain, "local"
		c.SampleRate, _ = ggufMetaUintExact(info, "lc.sample_rate")
		c.Codebooks, _ = ggufMetaUintExact(info, "lc.n_vq")
		stereo, _ := ggufMetaUintExact(info, "lc.stereo")
		c.Stereo = stereo == 1
		if c.Stereo {
			c.Channels = 2
		} else {
			c.Channels = 1
		}
		bare, _ := ggufMetaUintExact(info, "lc.bare_heads")
		if c.Stereo && bare == 1 {

			c.CodecExact = 32
		} else {
			c.CodecExact = c.Codebooks
		}
		c.TokenizerKind = "qwen2-bbpe"
		if c.SampleRate == 0 || c.Codebooks == 0 || !ggufHasTensorPrefix(info, "qwen3.blk.") || !ggufHasTensorPrefix(info, "lc.") || !ggufHasTensorPrefix(info, "local.") {
			return c, true, fmt.Errorf("moss-tts.cpp Local GGUF неполон: не подтверждены qwen3/local/lc tensors или lc metadata")
		}
	case "moss-tts-rt":
		c.Kind, c.Variant = mossTTSMain, "realtime"
		c.SampleRate, _ = ggufMetaUintExact(info, "rt.sample_rate")
		c.Codebooks, _ = ggufMetaUintExact(info, "rt.rvq")

		c.CodecExact = 32
		c.TokenizerKind = "qwen2-bbpe"
		if c.SampleRate == 0 || c.Codebooks == 0 || !ggufHasTensorPrefix(info, "qwen3.blk.") || !ggufHasTensorPrefix(info, "rt.embed.") || !ggufHasTensorPrefix(info, "rtl.") {
			return c, true, fmt.Errorf("moss-tts.cpp Realtime GGUF неполон: не подтверждены qwen3/rt/rtl tensors или rt metadata")
		}
	case "moss-tts-nano":
		c.Kind, c.Variant = mossTTSMain, "nano"
		c.SampleRate, _ = ggufMetaUintExact(info, "nano.sample_rate")
		c.Codebooks, _ = ggufMetaUintExact(info, "nano.n_vq")
		c.Channels = 2
		c.Stereo = true
		c.CodecExact = c.Codebooks
		c.TokenizerKind = "sp-unigram"
		if c.SampleRate == 0 || c.Codebooks == 0 || !ggufHasTensorPrefix(info, "nano.embed.") || !ggufHasTensorPrefix(info, "nano.head.") {
			return c, true, fmt.Errorf("moss-tts.cpp Nano GGUF неполон: не подтверждены nano tensors или nano metadata")
		}
	case "moss-audio-tokenizer", "moss-audio-tokenizer-nano":
		c.Kind, c.Variant = mossTTSCodec, "codec"
		c.SampleRate, _ = ggufMetaUintExact(info, "moss.at.sample_rate")
		c.Channels, _ = ggufMetaUintExact(info, "moss.at.channels")
		if c.Channels == 0 {
			c.Channels = 1
		}
		c.Codebooks, _ = ggufMetaUintExact(info, "moss.at.num_quantizers")
		codebookSize, _ := ggufMetaUintExact(info, "moss.at.codebook_size")
		if c.SampleRate == 0 || c.Codebooks == 0 || codebookSize == 0 || !(ggufHasTensorPrefix(info, "encoder.") || ggufHasTensorPrefix(info, "decoder.") || ggufHasTensorPrefix(info, "quantizer.")) {
			return c, true, fmt.Errorf("moss-tts.cpp codec GGUF неполон: не подтверждены moss.at metadata/tensors")
		}
	case "moss-tokenizer":
		c.Kind, c.Variant = mossTTSTokenizer, "tokenizer"
		c.TokenizerKind = strings.ToLower(strings.TrimSpace(info.Metadata["tokenizer.model"]))
		if c.TokenizerKind != "qwen2-bbpe" && c.TokenizerKind != "sp-unigram" {
			return c, true, fmt.Errorf("moss-tts.cpp tokenizer имеет неизвестный tokenizer.model=%q", c.TokenizerKind)
		}
		if len(info.StringArrays["tokenizer.tokens"]) == 0 && info.Metadata["tokenizer.tokens"] == "" {
			return c, true, fmt.Errorf("moss-tts.cpp tokenizer не содержит tokenizer.tokens")
		}
	default:
		return mossTTSContract{}, false, nil
	}
	return c, true, nil
}

func ggufHasTensorPrefix(info *GGUFInfo, prefix string) bool {
	if info == nil {
		return false
	}
	for _, name := range info.TensorNames {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func applyMossTTSCPPGGUFSemantics(c *Component, findings *[]Finding) bool {
	if c == nil || c.GGUF == nil {
		return false
	}
	mc, present, err := mossTTSContractFromGGUF(c.GGUF)
	if !present {
		return false
	}
	c.Runtime = MossTTSRuntime
	c.RuntimeOwner = MossTTSRuntime
	c.PipelineFamily = mc.Architecture
	c.Family = firstNonEmpty(c.GGUF.Name, mc.Architecture)
	if err != nil {
		*findings = append(*findings, Finding{Error, "MOSSTTS_GGUF_CONTRACT", err.Error()})
		setRole(c, "unknown", 100, "mosstts:invalid")
		return true
	}
	switch mc.Kind {
	case mossTTSMain:
		setRole(c, RoleMainModel, 100, "mosstts:architecture")
		c.Variant = firstNonEmpty(c.Quant, "main")
	case mossTTSCodec:
		setRole(c, RoleMossCodec, 100, "mosstts:codec")
		c.Variant = "codec"
	case mossTTSTokenizer:
		setRole(c, RoleMossTokenizer, 100, "mosstts:tokenizer")
		c.Variant = "tokenizer"
	}
	return true
}

func (a *App) validateMossTTSSingle(an *Analysis) {
	if an == nil || len(an.Components) != 1 {
		return
	}
	c := an.Components[0]
	mc, present, err := mossTTSContractFromGGUF(c.GGUF)
	if !present {
		return
	}
	an.Runtime = MossTTSRuntime
	an.Family = firstNonEmpty(c.Family, mc.Architecture)
	switch {
	case err != nil:
		an.Findings = append(an.Findings, Finding{Error, "MOSSTTS_SINGLE_CONTRACT", err.Error()})
	case mc.Kind == mossTTSMain:
		an.Kind = "tts-moss-" + mc.Variant
		an.Findings = append(an.Findings, Finding{Error, "MOSSTTS_SINGLE_INCOMPLETE", "MOSS-TTS main GGUF распознан, но для TTS требуются совместимые codec и tokenizer GGUF; выберите каталог полного комплекта."})
	case mc.Kind == mossTTSCodec:
		an.Kind = "audio-codec"
		an.Findings = append(an.Findings, Finding{Info, "MOSSTTS_SINGLE_CODEC", "MOSS Audio Tokenizer/Codec распознан; это самостоятельный codec-компонент moss-tts.cpp, а не TTS-модель."})
	case mc.Kind == mossTTSTokenizer:
		an.Kind = "tokenizer"
		an.Findings = append(an.Findings, Finding{Error, "MOSSTTS_SINGLE_TOKENIZER", "MOSS tokenizer распознан как ресурс moss-tts.cpp; отдельно он не является моделью."})
	}
}

func (a *App) refineMossTTSCPPPackage(an *Analysis) bool {
	if an == nil {
		return false
	}
	var mains, codecs, tokenizers []int
	present := false
	for i := range an.Components {
		c := &an.Components[i]
		if c.RuntimeOwner != MossTTSRuntime && c.Runtime != MossTTSRuntime {
			continue
		}
		present = true
		switch c.Role {
		case RoleMainModel:
			mains = append(mains, i)
		case RoleMossCodec:
			codecs = append(codecs, i)
		case RoleMossTokenizer:
			tokenizers = append(tokenizers, i)
		}
	}
	if !present {
		return false
	}

	an.Runtime = MossTTSRuntime
	an.Kind = "moss-tts-package"
	for i := range an.Components {
		an.Components[i].Selected = false
	}
	if len(mains) == 0 {
		an.Findings = append(an.Findings, Finding{Error, "MOSSTTS_MAIN_MISSING", "В комплекте moss-tts.cpp не найдена основная MOSS-TTS GGUF-модель."})
		return true
	}

	archSet := map[string]bool{}
	for _, idx := range mains {
		archSet[strings.ToLower(strings.TrimSpace(an.Components[idx].GGUF.Architecture))] = true
	}
	if len(archSet) != 1 {
		an.Findings = append(an.Findings, Finding{Error, "MOSSTTS_MAIN_AMBIGUOUS", "В каталоге найдены независимые MOSS-TTS архитектуры; один .omodel должен содержать только одну логическую модель."})
		return true
	}

	sort.SliceStable(mains, func(i, j int) bool {
		a, b := an.Components[mains[i]], an.Components[mains[j]]
		ra, rb := variantRank(normalizeManifestToken(a.Quant, "main")), variantRank(normalizeManifestToken(b.Quant, "main"))
		if ra == rb {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
		return ra > rb
	})
	mainIdx := mains[0]
	main := &an.Components[mainIdx]
	mainContract, _, err := mossTTSContractFromGGUF(main.GGUF)
	if err != nil {
		an.Findings = append(an.Findings, Finding{Error, "MOSSTTS_MAIN_CONTRACT", err.Error()})
		return true
	}
	main.Selected = true
	main.AlternativeGroup = "moss-main"
	main.SelectionReason = "наиболее качественный совместимый main GGUF"
	for _, idx := range mains[1:] {
		an.Components[idx].AlternativeGroup = "moss-main"
		an.Components[idx].SelectionReason = "альтернативный quant основной модели"
	}

	codecIdx := chooseMossTTSCodec(an.Components, codecs, mainContract)
	if codecIdx < 0 {
		an.Findings = append(an.Findings, Finding{Error, "MOSSTTS_CODEC_MISSING", fmt.Sprintf("Для MOSS-TTS %s не найден совместимый codec GGUF (sample rate/codebooks/channels).", mainContract.Variant)})
		return true
	}
	an.Components[codecIdx].Selected = true
	an.Components[codecIdx].SelectionReason = "совместимый MOSS Audio Tokenizer"

	tokenizerIdx := chooseMossTTSTokenizer(an.Components, tokenizers, mainContract.TokenizerKind)
	if tokenizerIdx < 0 {
		an.Findings = append(an.Findings, Finding{Error, "MOSSTTS_TOKENIZER_MISSING", fmt.Sprintf("Для MOSS-TTS %s не найден совместимый tokenizer GGUF (%s).", mainContract.Variant, mainContract.TokenizerKind)})
		return true
	}
	an.Components[tokenizerIdx].Selected = true
	an.Components[tokenizerIdx].SelectionReason = "совместимый MOSS tokenizer"

	an.Family = mainContract.Architecture
	an.Kind = "tts-moss-" + mainContract.Variant
	an.SuggestedName = safeName(stripExt(main.Name) + "-MAX")
	an.Confidence = 100
	an.Findings = append(an.Findings,
		Finding{Info, "MOSSTTS_PACKAGE", fmt.Sprintf("MOSS-TTS %s комплект структурно согласован: model + codec + tokenizer; runtime candidate=%s.", mainContract.Variant, MossTTSRuntime)},
		Finding{Info, "MOSSTTS_BASELINE", "Контракт проверен по moss-tts.cpp commit " + MossTTSValidatedCommit[:8] + "."},
	)
	return true
}

func chooseMossTTSCodec(cs []Component, idxs []int, main mossTTSContract) int {
	best := -1
	bestScore := -1
	for _, idx := range idxs {
		mc, present, err := mossTTSContractFromGGUF(cs[idx].GGUF)
		if !present || err != nil || mc.Kind != mossTTSCodec || mc.SampleRate != main.SampleRate {
			continue
		}
		if main.Channels > 0 && mc.Channels < main.Channels {
			continue
		}
		if main.CodecExact > 0 && mc.Codebooks != main.CodecExact {
			continue
		}
		if main.CodecMin > 0 && mc.Codebooks < main.CodecMin {
			continue
		}
		score := 10
		if mc.Codebooks == main.Codebooks {
			score += 3
		}
		if main.Channels > 0 && mc.Channels == main.Channels {
			score += 2
		}
		if score > bestScore || score == bestScore && best >= 0 && strings.ToLower(cs[idx].Name) < strings.ToLower(cs[best].Name) {
			best, bestScore = idx, score
		}
	}
	return best
}

func chooseMossTTSTokenizer(cs []Component, idxs []int, want string) int {
	for _, idx := range idxs {
		mc, present, err := mossTTSContractFromGGUF(cs[idx].GGUF)
		if present && err == nil && mc.Kind == mossTTSTokenizer && strings.EqualFold(mc.TokenizerKind, want) {
			return idx
		}
	}
	return -1
}

func verifyMossTTSCPPReplay(r *OModelReplayReport, pm *format1Manifest, entries map[string]*zip.File, container io.ReaderAt, containerSize int64) {
	if r == nil || pm == nil || pm.KV["runtime"] != MossTTSRuntime {
		return
	}
	var main, codec, tokenizer *mossTTSContract
	counts := map[string]int{}
	for _, p := range pm.Payloads {
		if !strings.HasSuffix(strings.ToLower(p.Name), ".gguf") {
			r.addFinding(Error, "MOSSTTS_REPLAY_NON_GGUF", p.Path+": moss-tts.cpp package ожидает GGUF payload")
			continue
		}
		z := entries[strings.ToLower(p.Path)]
		if z == nil || z.Method != zip.Store {
			continue
		}
		off, e := z.DataOffset()
		if e != nil {
			continue
		}
		info, e := parseGGUFSeekable(io.NewSectionReader(container, off, int64(z.UncompressedSize64)), z.UncompressedSize64)
		if e != nil {
			r.addFinding(Error, "MOSSTTS_REPLAY_GGUF", fmt.Sprintf("%s: %v", p.Path, e))
			continue
		}
		mc, present, e := mossTTSContractFromGGUF(info)
		if !present || e != nil {
			if e == nil {
				e = fmt.Errorf("не moss-tts.cpp GGUF")
			}
			r.addFinding(Error, "MOSSTTS_REPLAY_CONTRACT", fmt.Sprintf("%s: %v", p.Path, e))
			continue
		}
		switch p.Role {
		case "model":
			counts["model"]++
			if mc.Kind != mossTTSMain {
				r.addFinding(Error, "MOSSTTS_REPLAY_ROLE", p.Path+": manifest role=model не соответствует GGUF architecture")
			} else {
				copy := mc
				main = &copy
			}
		case "codec":
			counts["codec"]++
			if mc.Kind != mossTTSCodec {
				r.addFinding(Error, "MOSSTTS_REPLAY_ROLE", p.Path+": manifest role=codec не соответствует GGUF architecture")
			} else {
				copy := mc
				codec = &copy
			}
		case "tokenizer":
			counts["tokenizer"]++
			if mc.Kind != mossTTSTokenizer {
				r.addFinding(Error, "MOSSTTS_REPLAY_ROLE", p.Path+": manifest role=tokenizer не соответствует GGUF architecture")
			} else {
				copy := mc
				tokenizer = &copy
			}
		default:
			r.addFinding(Error, "MOSSTTS_REPLAY_ROLE", p.Path+": для moss-tts.cpp неизвестная роль "+p.Role)
		}
	}
	if counts["model"] != 1 || counts["codec"] != 1 || counts["tokenizer"] != 1 || len(pm.Payloads) != 3 {
		r.addFinding(Error, "MOSSTTS_REPLAY_LAYOUT", fmt.Sprintf("moss-tts.cpp .omodel должен содержать ровно model + codec + tokenizer; найдено model=%d codec=%d tokenizer=%d payload=%d", counts["model"], counts["codec"], counts["tokenizer"], len(pm.Payloads)))
		return
	}
	if main == nil || codec == nil || tokenizer == nil {
		return
	}
	if codec.SampleRate != main.SampleRate || main.Channels > 0 && codec.Channels < main.Channels || main.CodecExact > 0 && codec.Codebooks != main.CodecExact || main.CodecMin > 0 && codec.Codebooks < main.CodecMin {
		r.addFinding(Error, "MOSSTTS_REPLAY_CODEC", "codec несовместим с main MOSS-TTS по sample rate/channels/codebooks")
		return
	}
	if !strings.EqualFold(tokenizer.TokenizerKind, main.TokenizerKind) {
		r.addFinding(Error, "MOSSTTS_REPLAY_TOKENIZER", fmt.Sprintf("tokenizer=%s, main ожидает %s", tokenizer.TokenizerKind, main.TokenizerKind))
		return
	}
	if !strings.EqualFold(strings.TrimSpace(pm.KV["family"]), main.Architecture) {
		r.addFinding(Error, "MOSSTTS_REPLAY_FAMILY", fmt.Sprintf("manifest family=%q, GGUF architecture=%q", pm.KV["family"], main.Architecture))
		return
	}
	r.addFinding(Info, "MOSSTTS_REPLAY", fmt.Sprintf("moss-tts.cpp пакет подтверждён повторно: %s + codec + tokenizer.", main.Variant))
}
