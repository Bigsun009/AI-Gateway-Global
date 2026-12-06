// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"archive/zip"
	"fmt"
	"io"
	"strings"
)

const paddleOCRVL16CanonicalFamily = "PaddleOCR-VL-1.6"

func paddleOCRVL16Text(c Component) string {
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

func looksLikePaddleOCRVL16Main(c Component) bool {
	if c.Format != "gguf" || !isMainModelRole(c.Role) || c.GGUF == nil {
		return false
	}
	arch := strings.ToLower(strings.TrimSpace(c.GGUF.Architecture))
	if arch != "paddleocr" {
		return false
	}
	s := paddleOCRVL16Text(c)
	return (strings.Contains(s, "paddleocr-vl-1.6") || strings.Contains(s, "paddleocr_vl_1.6") || strings.Contains(s, "paddleocr vl 1.6")) &&
		!strings.Contains(s, "mmproj")
}

func isPaddleOCRVL16Projector(c Component) bool {
	if c.Format != "gguf" || !isProjectorRole(c.Role) || c.GGUF == nil {
		return false
	}
	typ := strings.ToLower(strings.TrimSpace(c.GGUF.Type))
	if typ != "mmproj" && typ != "projector" {
		return false
	}
	s := paddleOCRVL16Text(c)
	return strings.Contains(s, "paddleocr-vl-1.6") || strings.Contains(s, "paddleocr_vl_1.6") || strings.Contains(s, "paddleocr vl 1.6")
}

func paddleOCRVL16TemplateScore(c Component) int {
	if c.Role != "chat-template" || strings.ToLower(c.Ext) != ".jinja" {
		return -1
	}
	lowName := strings.ToLower(c.Name + " " + c.Rel)
	body := c.TextSample
	lowBody := strings.ToLower(body)
	score := 0
	if strings.Contains(lowName, "chat_template") || strings.Contains(lowName, "chat-template") {
		score += 30
	}
	if strings.Contains(lowName, "paddleocr") {
		score += 80
	}
	if strings.Contains(body, "<|IMAGE_START|>") && strings.Contains(body, "<|IMAGE_PLACEHOLDER|>") && strings.Contains(body, "<|IMAGE_END|>") {
		score += 220
	}
	if strings.Contains(lowBody, `message["role"]`) || strings.Contains(lowBody, "message['role']") {
		score += 30
	}
	if strings.Contains(body, "User:") && strings.Contains(body, "Assistant:") {
		score += 40
	}
	if strings.Contains(body, "{%") && strings.Contains(body, "{{") {
		score += 20
	}
	return score
}

func validatePaddleOCRVL16Bundle(an *Analysis, main Component, selectedProjectors []Component) {
	if an == nil || !looksLikePaddleOCRVL16Main(main) {
		return
	}

	projectorOK := len(selectedProjectors) == 1 && isPaddleOCRVL16Projector(selectedProjectors[0])
	if !projectorOK {
		an.Findings = append(an.Findings, Finding{Warning, "PADDLEOCRVL16_MMPROJ_MISSING", "PaddleOCR-VL-1.6 распознан, но полный комплект требует ровно один совместимый vision-projector (mmproj) семейства PaddleOCR-VL-1.6; сборка полного .omodel будет запрещена."})
	}

	best, bestScore, second := -1, -1, -1
	for i := range an.Components {
		score := paddleOCRVL16TemplateScore(an.Components[i])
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
	templateOK := best >= 0 && bestScore >= 250 && second != bestScore
	if !templateOK {
		an.Findings = append(an.Findings, Finding{Warning, "PADDLEOCRVL16_CHAT_TEMPLATE_MISSING", "PaddleOCR-VL-1.6 распознан, но полный комплект требует совместимый Jinja chat-template с image-маркерами PaddleOCR-VL; сборка полного .omodel будет запрещена."})
	} else {
		for i := range an.Components {
			c := &an.Components[i]
			if c.Role != "chat-template" {
				continue
			}
			c.AlternativeGroup = "paddleocr-vl-1.6-chat-template"
			if i == best {
				c.Selected = true
				c.SelectionReason = "PaddleOCR-VL-1.6: выбран совместимый multimodal Jinja chat-template"
			} else {
				c.Selected = false
				c.SelectionReason = "альтернативный chat-template не используется для PaddleOCR-VL-1.6"
			}
		}
	}

	an.Family = paddleOCRVL16CanonicalFamily
	an.Runtime = "llama.cpp"
	an.SuggestedName = "PaddleOCR-VL-1.6-MAX"
	if projectorOK && templateOK {
		an.Kind = "paddleocr-vl-1.6"
		an.Findings = append(an.Findings, Finding{Info, "PADDLEOCRVL16_BUNDLE", "Распознан полный PaddleOCR-VL-1.6 комплект: main GGUF + vision-projector + multimodal Jinja chat-template."})
	}
}

func verifyPaddleOCRVL16Replay(r *OModelReplayReport, pm *format1Manifest, entries map[string]*zip.File, container io.ReaderAt, containerSize int64) {
	if r == nil || pm == nil || !strings.EqualFold(strings.TrimSpace(pm.KV["runtime"]), "llama.cpp") {
		return
	}
	family := strings.ToLower(strings.TrimSpace(pm.KV["family"]))
	if !strings.Contains(family, "paddleocr-vl-1.6") && !strings.Contains(family, "paddleocr_vl_1.6") && !strings.Contains(family, "paddleocr vl 1.6") {
		return
	}

	var model, projector, tmpl *format1Payload
	for i := range pm.Payloads {
		p := &pm.Payloads[i]
		switch p.Role {
		case "model":
			if model != nil {
				r.addFinding(Error, "PADDLEOCRVL16_REPLAY_MODEL_COUNT", "PaddleOCR-VL-1.6 .omodel должен содержать ровно один main-model.")
			}
			model = p
		case "mmproj":
			if projector != nil {
				r.addFinding(Error, "PADDLEOCRVL16_REPLAY_MMPROJ_COUNT", "PaddleOCR-VL-1.6 .omodel должен содержать ровно один mmproj.")
			}
			projector = p
		case "config":
			if strings.HasSuffix(strings.ToLower(p.Name), ".jinja") {
				if tmpl != nil {
					r.addFinding(Error, "PADDLEOCRVL16_REPLAY_TEMPLATE_COUNT", "PaddleOCR-VL-1.6 .omodel должен содержать ровно один активный Jinja chat-template.")
				}
				tmpl = p
			}
		}
	}
	if model == nil {
		r.addFinding(Error, "PADDLEOCRVL16_REPLAY_MODEL_MISSING", "PaddleOCR-VL-1.6 .omodel не содержит main-model.")
	}
	if projector == nil {
		r.addFinding(Error, "PADDLEOCRVL16_REPLAY_MMPROJ_MISSING", "PaddleOCR-VL-1.6 .omodel не содержит mmproj.")
	}
	if tmpl == nil {
		r.addFinding(Error, "PADDLEOCRVL16_REPLAY_TEMPLATE_MISSING", "PaddleOCR-VL-1.6 .omodel не содержит multimodal Jinja chat-template.")
	}

	if model != nil {
		if z := entries[strings.ToLower(model.Path)]; z != nil {
			info, err := parseGGUFZipEntry(container, containerSize, z)
			if err != nil {
				r.addFinding(Error, "PADDLEOCRVL16_REPLAY_MODEL_GGUF", model.Name+": "+err.Error())
			} else if strings.ToLower(strings.TrimSpace(info.Architecture)) != "paddleocr" {
				r.addFinding(Error, "PADDLEOCRVL16_REPLAY_ARCH", fmt.Sprintf("PaddleOCR-VL-1.6 main-model требует general.architecture=paddleocr; найдено %q.", info.Architecture))
			}
		}
	}
	if projector != nil {
		if z := entries[strings.ToLower(projector.Path)]; z != nil {
			info, err := parseGGUFZipEntry(container, containerSize, z)
			if err != nil {
				r.addFinding(Error, "PADDLEOCRVL16_REPLAY_MMPROJ_GGUF", projector.Name+": "+err.Error())
			} else {
				typ := strings.ToLower(strings.TrimSpace(info.Type))
				if typ != "mmproj" && typ != "projector" && !strings.Contains(strings.ToLower(projector.Name), "mmproj") {
					r.addFinding(Error, "PADDLEOCRVL16_REPLAY_MMPROJ_TYPE", "PaddleOCR-VL-1.6 projector не подтверждён GGUF general.type/name.")
				}
			}
		}
	}
	if tmpl != nil {
		z := entries[strings.ToLower(tmpl.Path)]
		if z != nil && z.UncompressedSize64 <= 2<<20 {
			rr, err := z.Open()
			if err != nil {
				r.addFinding(Error, "PADDLEOCRVL16_REPLAY_TEMPLATE_OPEN", "Не удалось открыть PaddleOCR-VL-1.6 chat-template из payload.")
				return
			}
			b, readErr := io.ReadAll(io.LimitReader(rr, 2<<20))
			closeErr := rr.Close()
			if readErr != nil || closeErr != nil {
				r.addFinding(Error, "PADDLEOCRVL16_REPLAY_TEMPLATE_READ", "Не удалось прочитать PaddleOCR-VL-1.6 chat-template из payload.")
				return
			}
			body := string(b)
			if !strings.Contains(body, "<|IMAGE_START|>") || !strings.Contains(body, "<|IMAGE_PLACEHOLDER|>") || !strings.Contains(body, "<|IMAGE_END|>") || !strings.Contains(body, "User:") || !strings.Contains(body, "Assistant:") {
				r.addFinding(Error, "PADDLEOCRVL16_REPLAY_TEMPLATE_CONTRACT", "PaddleOCR-VL-1.6 chat-template не содержит обязательные multimodal image/user/assistant маркеры.")
			}
		}
	}
}
