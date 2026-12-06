// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"archive/zip"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

func verifyMiniCPMV47Replay(r *OModelReplayReport, pm *format1Manifest, entries map[string]*zip.File, container io.ReaderAt, containerSize int64) {
	if r == nil || pm == nil || pm.KV["runtime"] != "llama.cpp" {
		return
	}
	var mains []Component
	var projectors []Component
	var drafts []Component
	for _, p := range pm.Payloads {
		if !strings.HasSuffix(strings.ToLower(p.Name), ".gguf") {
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
			r.addFinding(Error, "MINICPMV47_REPLAY_GGUF", fmt.Sprintf("%s: %v", p.Path, e))
			return
		}
		c := Component{
			Name: p.Name, Rel: strings.TrimPrefix(filepath.ToSlash(p.Path), "payload/"),
			Format: "gguf", Runtime: "llama.cpp", RuntimeOwner: "llama.cpp",
			Family: firstNonEmpty(info.Name, stripModelTokens(p.Name)), GGUF: info, Selected: true,
		}
		// Manifest role=model also represents embedding and reranker in format 1.
		for idx := range r.Payloads {
			if r.Payloads[idx].Index == p.Index {
				rp := &r.Payloads[idx]
				rp.Architecture = info.Architecture
				if p.Role == "model" {
					rp.IntegratedMTP = ggufHasIntegratedMTP(info, p.Name)
					if IsCrispEmbedCandidate(c) {
						if hasRerankerIdentity(c.Family+" "+c.Name) || ggufLooksLikeReranker(info) {
							rp.IdentifiedRole = RoleReranker
						} else {
							rp.IdentifiedRole = RoleEmbeddingModel
						}
					}
				} else if p.Role == "mtp" || p.Role == "draft" {
					rp.SpeculativeType = ggufSpeculativeKind(info, p.Name)
				} else if p.Role == "mmproj" {
					rp.VisionEvidence, rp.AudioEvidence = projectorEvidence(info)
				}
				break
			}
		}
		switch p.Role {
		case "model":
			c.Role = RoleMainModel
			c.RoleConfidence = 100
			c.RoleSource = "manifest:model"
			mains = append(mains, c)
		case "mmproj":
			c.Role = RoleVisionProjector
			c.RoleConfidence = 100
			c.RoleSource = "manifest:mmproj"
			projectors = append(projectors, c)
		case "draft":
			c.SpeculativeType = ggufSpeculativeKind(info, p.Name)
			switch c.SpeculativeType {
			case "draft-dspark":
				c.Role = RoleDSparkDraft
			case "draft-dflash":
				c.Role = RoleDFlashDraft
			case "draft-eagle3":
				c.Role = RoleEagle3Draft
			default:
				c.Role = RoleDraftModel
			}
			c.RoleConfidence = 100
			c.RoleSource = "manifest:draft"
			drafts = append(drafts, c)
		}
	}

	var main *Component
	for i := range mains {
		if isMiniCPMV47Main(mains[i]) {
			if main != nil {
				r.addFinding(Error, "MINICPMV47_REPLAY_MAIN_COUNT", "В llama.cpp-пакете найдено несколько MiniCPM-V 4.7 main GGUF.")
				return
			}
			main = &mains[i]
		}
	}
	if main == nil {
		return
	}

	for _, f := range miniCPMV47MainContractFindings(*main) {
		r.addFinding(f.Severity, f.Code, f.Message)
	}
	if len(projectors) != 1 {
		r.addFinding(Error, "MINICPMV47_REPLAY_MMPROJ_COUNT", fmt.Sprintf("MiniCPM-V 4.7 .omodel должен содержать ровно один выбранный mmproj; найдено %d.", len(projectors)))
		return
	}
	for _, f := range miniCPMV47ProjectorContractFindings(projectors[0]) {
		r.addFinding(f.Severity, f.Code, f.Message)
	}
	if !knownHardCompanionPair(*main, projectors[0]) {
		r.addFinding(Error, "MINICPMV47_REPLAY_PAIR", "Main GGUF и mmproj не образуют доказанную MiniCPM-V 4.7 пару по GGUF contract.")
		return
	}

	for _, d := range drafts {
		if strings.Contains(strings.ToLower(d.Name), "dspark") && d.SpeculativeType != "draft-dspark" {
			r.addFinding(Error, "MINICPMV47_REPLAY_DSPARK_KIND", d.Name+": файл заявлен как DSpark, но GGUF contract не подтверждает DSpark draft.")
			continue
		}
		if d.SpeculativeType != "draft-dspark" {
			continue
		}
		state, _, fs := evaluateSpeculativeBinding(*main, d)
		for _, f := range fs {
			r.addFinding(f.Severity, f.Code, f.Message)
		}
		if state == "invalid" {
			r.addFinding(Error, "MINICPMV47_REPLAY_DSPARK_BINDING", d.Name+": DSpark не совместим с target main-model.")
		}
		pc := checkSpeculativeProtocolContract(d)
		for _, f := range pc.Findings {
			r.addFinding(f.Severity, f.Code, f.Message)
		}
		if pc.State == "invalid" {
			r.addFinding(Error, "MINICPMV47_REPLAY_DSPARK_PROTOCOL", d.Name+": DSpark protocol contract недействителен.")
		} else {
			r.addFinding(Info, "MINICPMV47_REPLAY_DSPARK", d.Name+": DSpark speculative sidecar подтверждён повторно.")
		}
	}

	r.addFinding(Info, "MINICPMV47_REPLAY", fmt.Sprintf("MiniCPM-V 4.7 комплект подтверждён повторно: main + %s; требуется llama.cpp с PR #%d или новее.", miniCPMV47ProjectorMode(projectors[0]), minicpmV47RequiredLlamaPR))
}
