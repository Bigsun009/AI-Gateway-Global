// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"fmt"
	"strings"
)

// MiniCPM-V 4.7 landed in upstream llama.cpp in PR #29416. The model uses a
// new canvas M-RoPE contract: the language GGUF carries {arch}.rope.section_order
// and the projector carries MiniCPM-V 4.7 metadata plus v.tok_embd_sep.
// These are runtime semantics, not filename conventions.
const minicpmV47RequiredLlamaPR = 29416

func miniCPMV47IdentityText(c Component) string {
	if c.GGUF == nil {
		return strings.ToLower(c.Name + " " + c.Family)
	}
	return strings.ToLower(strings.Join([]string{
		c.Name, c.Family, c.GGUF.Name,
		c.GGUF.Metadata["general.basename"],
		c.GGUF.Metadata["general.description"],
	}, " "))
}

func isMiniCPMV47Identity(s string) bool {
	s = strings.ToLower(strings.NewReplacer("_", "-", ".", "-").Replace(s))
	return (strings.Contains(s, "minicpm-v-4-7") || strings.Contains(s, "minicpmv4-7") || strings.Contains(s, "minicpmv47"))
}

func isMiniCPMV47Main(c Component) bool {
	if c.GGUF == nil || !isMainModelRole(c.Role) {
		return false
	}
	arch := strings.ToLower(strings.TrimSpace(c.GGUF.Architecture))
	if arch != "qwen35" && arch != "qwen35moe" && arch != "qwen3.5" && arch != "qwen3.5moe" {

		return isMiniCPMV47Identity(miniCPMV47IdentityText(c))
	}
	if isMiniCPMV47Identity(miniCPMV47IdentityText(c)) {
		return true
	}

	if order, ok := ggufMetaExact(c.GGUF, arch+".rope.section_order"); ok && strings.EqualFold(order, "zyxt") {
		return true
	}
	return false
}

func miniCPMV47ProjectorMode(c Component) string {
	if c.GGUF == nil || !isProjectorRole(c.Role) {
		return ""
	}
	if v, ok := ggufMetaUintExact(c.GGUF, "clip.vision.projector.scale_factor"); ok {
		switch v {
		case 2:
			return "4x"
		case 4:
			return "16x"
		}
	}
	low := strings.ToLower(c.Name + " " + c.Rel)
	if strings.Contains(low, "-4x") || strings.Contains(low, "_4x") || strings.Contains(low, ".4x") {
		return "4x"
	}
	if strings.Contains(low, "mmproj") {
		return "16x"
	}
	return ""
}

func isMiniCPMV47Projector(c Component) bool {
	if c.GGUF == nil || !isProjectorRole(c.Role) {
		return false
	}
	if v, ok := ggufMetaExact(c.GGUF, "clip.projector_type"); ok && strings.EqualFold(strings.TrimSpace(v), "minicpmv4_7") {
		return true
	}

	if ggufHasTensorLike(c.GGUF, "v.tok_embd_sep") {
		return true
	}
	return false
}

func miniCPMV47MainContractFindings(main Component) []Finding {
	if !isMiniCPMV47Main(main) || main.GGUF == nil {
		return nil
	}
	var out []Finding
	arch := strings.ToLower(strings.TrimSpace(main.GGUF.Architecture))
	if arch != "qwen35" && arch != "qwen35moe" && arch != "qwen3.5" && arch != "qwen3.5moe" {
		out = append(out, Finding{Error, "MINICPMV47_ARCH", fmt.Sprintf("MiniCPM-V 4.7 требует Qwen3.5 text tower; обнаружена architecture=%q: %s", arch, main.Name)})
		return out
	}
	key := arch + ".rope.section_order"
	order, ok := ggufMetaExact(main.GGUF, key)
	if !ok || strings.TrimSpace(order) == "" {
		out = append(out, Finding{Error, "MINICPMV47_MROPE_ORDER_MISSING", fmt.Sprintf("%s не содержит обязательный MiniCPM-V 4.7 M-RoPE ключ %s; старые конверсии могут загружаться, но интерпретировать изображение неверно.", main.Name, key)})
	} else if !strings.EqualFold(strings.TrimSpace(order), "zyxt") {
		out = append(out, Finding{Error, "MINICPMV47_MROPE_ORDER", fmt.Sprintf("%s: %s=%q; для MiniCPM-V 4.7 ожидается zyxt.", main.Name, key, order)})
	} else {
		out = append(out, Finding{Info, "MINICPMV47_MROPE", fmt.Sprintf("MiniCPM-V 4.7 M-RoPE подтверждён: %s=zyxt.", key)})
	}
	out = append(out, Finding{Info, "MINICPMV47_LLAMA_BASELINE", fmt.Sprintf("Для выполнения этого комплекта нужен llama.cpp, включающий PR #%d или более свежий совместимый runtime; формат .omodel остаётся v1.", minicpmV47RequiredLlamaPR)})
	return out
}

func miniCPMV47ProjectorContractFindings(projector Component) []Finding {
	if projector.GGUF == nil || !isProjectorRole(projector.Role) {
		return nil
	}
	var out []Finding
	typ, typOK := ggufMetaExact(projector.GGUF, "clip.projector_type")
	if !typOK || !strings.EqualFold(strings.TrimSpace(typ), "minicpmv4_7") {
		out = append(out, Finding{Error, "MINICPMV47_PROJECTOR_TYPE", fmt.Sprintf("%s не объявляет clip.projector_type=minicpmv4_7; generic/старый mmproj не считается совместимым с MiniCPM-V 4.7.", projector.Name)})
	}
	if !ggufHasTensorLike(projector.GGUF, "v.tok_embd_sep") {
		out = append(out, Finding{Error, "MINICPMV47_PROJECTOR_SEPARATOR", fmt.Sprintf("%s не содержит обязательный tensor v.tok_embd_sep из MiniCPM-V 4.7 projector contract.", projector.Name)})
	}
	mode := miniCPMV47ProjectorMode(projector)
	switch mode {
	case "4x":
		out = append(out, Finding{Info, "MINICPMV47_PROJECTOR_4X", fmt.Sprintf("%s: режим 4x — повышенная детализация, примерно в 4 раза больше визуальных токенов и выше расход контекста.", projector.Name)})
	case "16x":
		out = append(out, Finding{Info, "MINICPMV47_PROJECTOR_16X", fmt.Sprintf("%s: штатный 16x projector — меньше визуальных токенов и расхода контекста.", projector.Name)})
	default:
		out = append(out, Finding{Error, "MINICPMV47_PROJECTOR_SCALE", fmt.Sprintf("%s: не удалось доказать downsample mode по clip.vision.projector.scale_factor (ожидается 2 для 4x или 4 для 16x).", projector.Name)})
	}
	return out
}

func validateMiniCPMV47Bundle(an *Analysis, main Component, projectors, drafts []Component) {
	if an == nil || !isMiniCPMV47Main(main) {
		return
	}
	an.Findings = append(an.Findings, miniCPMV47MainContractFindings(main)...)
	if len(projectors) == 0 {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "MINICPMV47_MMPROJ_MISSING", "MiniCPM-V 4.7 — мультимодальная модель; для .omodel-комплекта требуется совместимый mmproj MiniCPM-V 4.7."})
		return
	}
	for _, p := range projectors {
		fs := miniCPMV47ProjectorContractFindings(p)
		an.Findings = append(an.Findings, fs...)
		if hasErrors(fs) {
			an.Valid = false
		}
	}
	for _, d := range drafts {
		if d.SpeculativeType == "draft-dspark" {
			an.Findings = append(an.Findings, Finding{Info, "MINICPMV47_DSPARK", fmt.Sprintf("%s распознан как опциональный DSpark speculative draft для target MiniCPM-V 4.7; он дополняет main+mmproj и не заменяет vision-projector.", d.Name)})
		}
	}
}

func miniCPMV47ProjectorPreference(main, c Component) int {
	if !isMiniCPMV47Main(main) || !isMiniCPMV47Projector(c) {
		return 0
	}

	switch miniCPMV47ProjectorMode(c) {
	case "4x":
		return 180
	case "16x":
		return 140
	default:
		return 80
	}
}
