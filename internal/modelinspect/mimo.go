// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"archive/zip"
	"fmt"
	"io"
	"strings"
)

const mimoV26CanonicalFamily = "MiMo-V2.6-Distill-Qwen-9B"

func mimoV26Text(c Component) string {
	var b strings.Builder
	b.WriteString(c.Name)
	b.WriteByte(' ')
	b.WriteString(c.Rel)
	b.WriteByte(' ')
	b.WriteString(c.Family)
	if c.GGUF != nil {
		b.WriteByte(' ')
		b.WriteString(c.GGUF.Name)
		b.WriteByte(' ')
		b.WriteString(c.GGUF.Architecture)
		b.WriteByte(' ')
		b.WriteString(c.GGUF.Metadata["general.basename"])
		b.WriteByte(' ')
		b.WriteString(c.GGUF.Metadata["general.description"])
	}
	return strings.ToLower(b.String())
}

func looksLikeMiMoV26Main(c Component) bool {
	if c.Format != "gguf" || !isMainModelRole(c.Role) || c.GGUF == nil {
		return false
	}
	s := mimoV26Text(c)
	return (strings.Contains(s, "mimo-v2.6") || strings.Contains(s, "mimo_v2.6") || strings.Contains(s, "mimo v2.6")) &&
		(strings.Contains(s, "distill") || strings.Contains(s, "qwen-9b") || strings.Contains(s, "qwen 9b"))
}

func isMiMoV26Projector(c Component) bool {
	if c.Format != "gguf" || !isProjectorRole(c.Role) || c.GGUF == nil {
		return false
	}
	s := mimoV26Text(c)
	return strings.Contains(s, "mimo-v2.6") || strings.Contains(s, "mimo_v2.6") || strings.Contains(s, "mimo v2.6")
}

func mimoTemplateScore(c Component) int {
	if c.Role != "chat-template" || strings.ToLower(c.Ext) != ".jinja" {
		return -1
	}
	lowName := strings.ToLower(c.Name + " " + c.Rel)
	lowBody := strings.ToLower(c.TextSample)
	score := 0
	if strings.Contains(lowName, "mimo-v2.6") || strings.Contains(lowName, "mimo_v2.6") || strings.Contains(lowName, "mimo v2.6") {
		score += 160
	}
	if strings.Contains(lowName, "distill") {
		score += 40
	}
	if strings.Contains(lowName, "chat-template") || strings.Contains(lowName, "chat_template") {
		score += 30
	}
	if strings.Contains(lowBody, "enable_thinking") {
		score += 180
	}
	if strings.Contains(lowBody, "tool_calls") || strings.Contains(lowBody, "<tools>") || strings.Contains(lowBody, "tools") {
		score += 40
	}
	if strings.Contains(c.TextSample, "{%") || strings.Contains(c.TextSample, "{{") {
		score += 20
	}
	return score
}

func validateMiMoV26Bundle(an *Analysis, main Component, selectedProjectors []Component) {
	if an == nil || !looksLikeMiMoV26Main(main) {
		return
	}

	arch := strings.ToLower(strings.TrimSpace(main.GGUF.Architecture))
	if arch != "qwen35" && arch != "qwen3.5" && arch != "qwen3_5" {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "MIMO26_ARCH", fmt.Sprintf("MiMo-V2.6 требует Qwen3.5 GGUF backbone; найдено general.architecture=%q.", main.GGUF.Architecture)})
	}

	projectorOK := len(selectedProjectors) == 1 && isMiMoV26Projector(selectedProjectors[0])
	if !projectorOK {
		an.Findings = append(an.Findings, Finding{Warning, "MIMO26_MMPROJ_MISSING", "MiMo-V2.6 распознан, но полный мультимодальный комплект требует ровно один совместимый vision-projector (mmproj) этого же семейства; сборка полного .omodel будет запрещена."})
	}

	best, bestScore, second := -1, -1, -1
	for i := range an.Components {
		score := mimoTemplateScore(an.Components[i])
		if score < 0 {
			continue
		}
		if score > bestScore {
			second = bestScore
			bestScore = score
			best = i
		} else if score > second {
			second = score
		}
	}
	templateOK := best >= 0 && bestScore >= 180 && second != bestScore
	if !templateOK {
		an.Findings = append(an.Findings, Finding{Warning, "MIMO26_CHAT_TEMPLATE_MISSING", "MiMo-V2.6 распознан, но полный комплект требует внешний Jinja chat-template с поддержкой enable_thinking; без него анализ модели допустим, а сборка полного .omodel запрещена."})
	} else {
		for i := range an.Components {
			c := &an.Components[i]
			if c.Role != "chat-template" {
				continue
			}
			c.AlternativeGroup = "mimo-chat-template"
			if i == best {
				c.Selected = true
				c.SelectionReason = "MiMo-V2.6: выбран внешний patched chat-template с enable_thinking"
			} else {
				c.Selected = false
				c.SelectionReason = "альтернативный/stock chat-template не используется для MiMo-V2.6"
			}
		}
		lowBody := strings.ToLower(an.Components[best].TextSample)
		if !strings.Contains(lowBody, "enable_thinking") {
			templateOK = false
			an.Findings = append(an.Findings, Finding{Warning, "MIMO26_CHAT_TEMPLATE_THINKING", "Найденный MiMo chat-template не содержит enable_thinking; сборка полного .omodel запрещена."})
		}
	}

	an.Family = mimoV26CanonicalFamily
	an.Runtime = "llama.cpp"
	if projectorOK && templateOK {
		an.Kind = "mimo-v2.6-distill-qwen-9b"
		an.Findings = append(an.Findings, Finding{Info, "MIMO26_BUNDLE", "Распознан полный MiMo-V2.6-Distill-Qwen-9B комплект: main GGUF + vision-projector + внешний Jinja chat-template."})
	}
}

func verifyMiMoV26Replay(r *OModelReplayReport, pm *format1Manifest, entries map[string]*zip.File, container io.ReaderAt, containerSize int64) {
	if r == nil || pm == nil || !strings.EqualFold(strings.TrimSpace(pm.KV["runtime"]), "llama.cpp") {
		return
	}
	family := strings.ToLower(strings.TrimSpace(pm.KV["family"]))
	if !strings.Contains(family, "mimo-v2.6") && !strings.Contains(family, "mimo_v2.6") && !strings.Contains(family, "mimo v2.6") {
		return
	}

	var model, projector, tmpl *format1Payload
	for i := range pm.Payloads {
		p := &pm.Payloads[i]
		switch p.Role {
		case "model":
			if model != nil {
				r.addFinding(Error, "MIMO26_REPLAY_MODEL_COUNT", "MiMo-V2.6 .omodel должен содержать ровно один main-model.")
			}
			model = p
		case "mmproj":
			if projector != nil {
				r.addFinding(Error, "MIMO26_REPLAY_MMPROJ_COUNT", "MiMo-V2.6 .omodel должен содержать ровно один mmproj.")
			}
			projector = p
		case "config":
			if strings.HasSuffix(strings.ToLower(p.Name), ".jinja") && (strings.Contains(strings.ToLower(p.Name), "chat") || strings.Contains(strings.ToLower(p.Name), "mimo")) {
				if tmpl != nil {
					r.addFinding(Error, "MIMO26_REPLAY_TEMPLATE_COUNT", "MiMo-V2.6 .omodel должен содержать ровно один активный Jinja chat-template.")
				}
				tmpl = p
			}
		}
	}
	if model == nil {
		r.addFinding(Error, "MIMO26_REPLAY_MODEL_MISSING", "MiMo-V2.6 .omodel не содержит main-model.")
	}
	if projector == nil {
		r.addFinding(Error, "MIMO26_REPLAY_MMPROJ_MISSING", "MiMo-V2.6 .omodel не содержит mmproj.")
	}
	if tmpl == nil {
		r.addFinding(Warning, "MIMO26_REPLAY_TEMPLATE_MISSING", "MiMo-V2.6 .omodel не содержит внешний Jinja chat-template.")
	}

	checkGGUF := func(p *format1Payload, wantProjector bool) {
		if p == nil {
			return
		}
		z := entries[strings.ToLower(p.Path)]
		if z == nil {
			return
		}
		info, err := parseGGUFZipEntry(container, containerSize, z)
		if err != nil {
			r.addFinding(Error, "MIMO26_REPLAY_GGUF", p.Name+": "+err.Error())
			return
		}
		text := strings.ToLower(p.Name + " " + info.Name + " " + info.Architecture + " " + info.Metadata["general.description"])
		if wantProjector {
			typ := strings.ToLower(strings.TrimSpace(info.Type))
			if typ != "mmproj" && typ != "projector" && !strings.Contains(strings.ToLower(p.Name), "mmproj") {
				r.addFinding(Error, "MIMO26_REPLAY_MMPROJ_TYPE", "MiMo-V2.6 projector не подтверждён GGUF general.type/name.")
			}
			if !strings.Contains(text, "mimo-v2.6") && !strings.Contains(text, "mimo_v2.6") && !strings.Contains(text, "mimo v2.6") {
				r.addFinding(Error, "MIMO26_REPLAY_MMPROJ_FAMILY", "MiMo-V2.6 projector не подтверждает семейство MiMo-V2.6.")
			}
			return
		}
		arch := strings.ToLower(strings.TrimSpace(info.Architecture))
		if arch != "qwen35" && arch != "qwen3.5" && arch != "qwen3_5" {
			r.addFinding(Error, "MIMO26_REPLAY_ARCH", "MiMo-V2.6 main-model не подтверждает Qwen3.5 GGUF architecture.")
		}
	}
	checkGGUF(model, false)
	checkGGUF(projector, true)

	if tmpl != nil {
		z := entries[strings.ToLower(tmpl.Path)]
		if z != nil && z.UncompressedSize64 <= 2<<20 {
			rr, err := z.Open()
			if err == nil {
				b, readErr := io.ReadAll(io.LimitReader(rr, 2<<20))
				closeErr := rr.Close()
				if readErr != nil || closeErr != nil {
					r.addFinding(Warning, "MIMO26_REPLAY_TEMPLATE_READ", "Не удалось прочитать MiMo chat-template из payload.")
				} else if !strings.Contains(strings.ToLower(string(b)), "enable_thinking") {
					r.addFinding(Warning, "MIMO26_REPLAY_TEMPLATE_THINKING", "MiMo chat-template не содержит enable_thinking.")
				}
			} else {
				r.addFinding(Warning, "MIMO26_REPLAY_TEMPLATE_OPEN", "Не удалось открыть MiMo chat-template из payload.")
			}
		}
	}
}
