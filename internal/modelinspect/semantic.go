// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Semantic role inference intentionally treats file and directory names only as weak evidence.
// Stronger evidence comes from small configs/dictionaries and from the topology of sibling files.
type semanticScore struct {
	det   int
	rec   int
	ru    int
	multi int
}

var semanticWordRE = regexp.MustCompile(`[^a-z0-9]+`)

func semanticWords(s string) map[string]bool {
	s = strings.ToLower(s)
	s = semanticWordRE.ReplaceAllString(s, " ")
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		if len(w) > 1 {
			out[w] = true
		}
	}
	return out
}

func hasWord(ws map[string]bool, xs ...string) bool {
	for _, x := range xs {
		if ws[x] {
			return true
		}
	}
	return false
}

func hasAnyText(s string, xs ...string) bool {
	s = strings.ToLower(s)
	for _, x := range xs {
		if strings.Contains(s, strings.ToLower(x)) {
			return true
		}
	}
	return false
}

func scoreSemanticGroup(group string, cs []Component) semanticScore {
	var sc semanticScore
	gw := semanticWords(group)
	if hasWord(gw, "det", "detect", "detector", "detection") {
		sc.det += 3
	}
	if hasWord(gw, "rec", "recognizer", "recognition") {
		sc.rec += 3
	}
	if hasWord(gw, "ru", "rus", "russian", "cyrillic", "eslav", "cyr") {
		sc.ru += 4
	}
	if hasWord(gw, "multi", "multilingual", "latin", "global", "universal") {
		sc.multi += 3
	}

	for _, c := range cs {
		t := strings.ToLower(c.TextSample)
		if t == "" {
			continue
		}

		if hasAnyText(t,
			"model_type: det", `"model_type":"det"`, `"model_type": "det"`,
			"dbpostprocess", "detresizefortest", "replkfpn", "dicebce", "dbhead", "eastpostprocess", "sastpostprocess") {
			sc.det += 10
		}
		if hasAnyText(t, "algorithm: db", `"algorithm":"db"`, `"algorithm": "db"`) {
			sc.det += 5
		}

		if hasAnyText(t,
			"model_type: rec", `"model_type":"rec"`, `"model_type": "rec"`,
			"ctclabeldecode", "recresizeimg", "character_dict_path", "ctchead", "nrtrhead", "lightsvtr", "svtr") {
			sc.rec += 9
		}
		if hasAnyText(t, "pp-ocrv6_medium_rec", "ppocrv6_medium_rec", "pp-ocrv6_small_rec", "ppocrv6_small_rec", "pp-ocrv6_tiny_rec", "ppocrv6_tiny_rec", "ppocrv6_dict") {
			sc.rec += 4
			sc.multi += 8
		}
		if hasAnyText(t, "russian", "cyrillic", "кирил", "русск", "eslav", "ppocrv5_cyrillic") {
			sc.rec += 4
			sc.ru += 10
		}

		if c.Role == "dictionary" || looksLikeDictionarySample(c.TextSample) {
			if cyrillicRatio(c.TextSample) >= 0.08 {
				sc.rec += 3
				sc.ru += 8
			} else if dictionaryLineCount(c.TextSample) >= 32 {
				sc.rec += 2
				sc.multi += 2
			}
		}
	}
	return sc
}

func looksLikeModelConfigSample(s string) bool {
	if strings.TrimSpace(s) == "" {
		return false
	}
	l := strings.ToLower(s)
	keys := []string{"model_type", "model_name", "architecture", "algorithm", "postprocess", "preprocess", "character_dict_path", "global:", `"global"`}
	n := 0
	for _, k := range keys {
		if strings.Contains(l, k) {
			n++
		}
	}
	return n >= 2
}

func dictionaryLineCount(s string) int {
	n := 0
	for _, ln := range strings.Split(s, "\n") {
		if strings.TrimSpace(ln) != "" {
			n++
		}
	}
	return n
}

func looksLikeDictionarySample(s string) bool {
	if strings.TrimSpace(s) == "" {
		return false
	}
	lines := strings.Split(s, "\n")
	nonEmpty, compact := 0, 0
	for _, ln := range lines {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		nonEmpty++
		if utf8.RuneCountInString(ln) <= 64 && !strings.ContainsAny(ln, "{}[]=:,") {
			compact++
		}
		if nonEmpty >= 256 {
			break
		}
	}
	return nonEmpty >= 8 && compact*100/nonEmpty >= 75
}

func cyrillicRatio(s string) float64 {
	total, cyr := 0, 0
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			total++
			if unicode.In(r, unicode.Cyrillic) {
				cyr++
			}
		}
	}
	if total == 0 {
		return 0
	}
	return float64(cyr) / float64(total)
}

func roleFromSemanticScore(sc semanticScore) string {
	if sc.det >= 7 && sc.det >= sc.rec+2 {
		return "detector"
	}
	if sc.rec >= 7 && sc.rec >= sc.det+2 {
		if sc.ru >= sc.multi+3 && sc.ru >= 5 {
			return "recognizer-ru"
		}
		if sc.multi >= sc.ru+2 && sc.multi >= 4 {
			return "recognizer-multi"
		}
		return "recognizer"
	}
	return ""
}

func semanticRoleConfidence(sc semanticScore, role string) int {
	switch role {
	case "detector":
		return sc.det
	case "recognizer-ru":
		return sc.rec + sc.ru
	case "recognizer-multi":
		return sc.rec + sc.multi
	case "recognizer":
		return sc.rec
	default:
		return 0
	}
}

func inferONNXGraphRole(info *ONNXInfo) string {
	if info == nil {
		return ""
	}
	in := strings.ToLower(strings.Join(info.Inputs, " "))
	out := strings.ToLower(strings.Join(info.Outputs, " "))
	ops := strings.ToLower(strings.Join(info.Ops, " "))
	all := in + " " + out + " " + ops

	if strings.Contains(in, "input_features") || strings.Contains(in, "mel") || strings.Contains(in, "audio_features") {
		if strings.Contains(out, "hidden") || strings.Contains(out, "encoder") || strings.Contains(out, "last_hidden_state") {
			return "encoder"
		}
	}
	if strings.Contains(in, "input_ids") || strings.Contains(in, "decoder_input") {
		if strings.Contains(in, "encoder_hidden") || strings.Contains(in, "encoder_attention") {
			if strings.Contains(in, "past_key") || strings.Contains(out, "present") || strings.Contains(out, "past_key") {
				return "decoder-merged"
			}
			return "decoder"
		}
	}
	if strings.Contains(all, "joiner") && strings.Contains(in, "encoder") && strings.Contains(in, "decoder") {
		return "joiner"
	}
	return ""
}

// refineFolderSemantics performs a second, semantic pass over sibling groups.
// It is deliberately independent from exact file names such as inference.onnx/model.onnx.
func refineFolderSemantics(an *Analysis) {
	byGroup := map[string][]int{}
	for i := range an.Components {
		byGroup[an.Components[i].Group] = append(byGroup[an.Components[i].Group], i)
	}

	type unresolvedGroup struct {
		name  string
		idx   []int
		role  string
		score int
	}
	groups := make([]unresolvedGroup, 0, len(byGroup))

	for g, idxs := range byGroup {
		cs := make([]Component, 0, len(idxs))
		for _, i := range idxs {
			cs = append(cs, an.Components[i])
		}
		sc := scoreSemanticGroup(g, cs)
		role := roleFromSemanticScore(sc)
		conf := semanticRoleConfidence(sc, role)

		for _, i := range idxs {
			c := &an.Components[i]
			if c.Role == "unknown" && c.Ext == ".txt" && looksLikeDictionarySample(c.TextSample) {
				setRole(c, "dictionary", 78, "resource:dictionary-content")
			}
			if c.Role == "unknown" && (c.Ext == ".json" || c.Ext == ".yml" || c.Ext == ".yaml") && looksLikeModelConfigSample(c.TextSample) {
				setRole(c, "model-config", 78, "resource:config-content")
			}
		}

		for _, i := range idxs {
			c := &an.Components[i]
			if c.Format != "onnx" {
				continue
			}
			if gr := inferONNXGraphRole(c.ONNX); gr != "" && (c.Role == "model" || c.Role == "recognizer" || c.Role == "encoder" || c.Role == "decoder") {
				setRole(c, gr, 92, "onnx:graph-io")
			}
		}

		if role != "" {
			for _, i := range idxs {
				c := &an.Components[i]
				if c.Format != "onnx" {
					continue
				}
				switch c.Role {
				case "model", "recognizer":
					setRole(c, role, minInt(90, 65+conf), "config:semantic-group")
				case "detector", "recognizer-ru", "recognizer-multi":
					if role != c.Role && conf >= 15 {
						setRole(c, role, minInt(94, 70+conf), "config:semantic-group")
					}
				}
			}
		}

		effectiveRole := role
		if effectiveRole == "" {
			for _, i := range idxs {
				switch an.Components[i].Role {
				case "recognizer-ru", "recognizer-multi", "recognizer":
					effectiveRole = an.Components[i].Role
				}
			}
		}
		if effectiveRole == "recognizer-ru" || effectiveRole == "recognizer-multi" || effectiveRole == "recognizer" {
			for _, i := range idxs {
				c := &an.Components[i]
				if c.Role == "unknown" && c.Ext == ".txt" && c.Size <= 16<<20 {
					setRole(c, "dictionary", 82, "topology:recognizer-resource")
				}
			}
		}
		groups = append(groups, unresolvedGroup{name: g, idx: idxs, role: role, score: conf})
	}

	rootHint := strings.ToLower(filepath.Base(an.Source))
	ocrHint := an.TargetProfile == ProfilePPOCRMaxRUEN || strings.Contains(rootHint, "ocr") || strings.Contains(rootHint, "text")
	det, ru, multi := 0, 0, 0
	var genericONNX []int
	for i := range an.Components {
		c := &an.Components[i]
		if c.Format != "onnx" {
			continue
		}
		switch c.Role {
		case "detector":
			det++
		case "recognizer-ru":
			ru++
		case "recognizer-multi":
			multi++
		case "recognizer", "model":
			genericONNX = append(genericONNX, i)
		}
	}
	if ocrHint {
		if det == 0 && ru == 1 && multi == 1 && len(genericONNX) == 1 {
			setRole(&an.Components[genericONNX[0]], "detector", 84, "topology:ocr-triple")
		}
		if multi == 0 && det == 1 && ru == 1 && len(genericONNX) == 1 {
			setRole(&an.Components[genericONNX[0]], "recognizer-multi", 84, "topology:ocr-triple")
		}
		if ru == 0 && det == 1 && multi == 1 && len(genericONNX) == 1 {

			idx := genericONNX[0]
			g := an.Components[idx].Group
			sc := scoreSemanticGroup(g, componentsForGroup(an.Components, g))
			if sc.ru >= 5 {
				setRole(&an.Components[idx], "recognizer-ru", 86, "topology:ocr-cyrillic")
			}
		}
	}
}

func componentsForGroup(cs []Component, group string) []Component {
	out := make([]Component, 0)
	for _, c := range cs {
		if c.Group == group {
			out = append(out, c)
		}
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
