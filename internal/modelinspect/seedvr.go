// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"archive/zip"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

const (
	seedVR2Family3B      = "SeedVR2-3B"
	seedVR2Family7B      = "SeedVR2-7B"
	seedVR2Family7BSharp = "SeedVR2-7B-Sharp"
	seedVRFamily3B       = "SeedVR-3B"
)

type seedVRProfile struct {
	ID       string
	Family   string
	MainName string
	NeedPos  bool
	NeedNeg  bool
	AllowVAE []string
}

var seedVRProfiles = []seedVRProfile{
	{ID: "seedvr2-3b-official", Family: seedVR2Family3B, MainName: "seedvr2_ema_3b.pth", NeedPos: true, NeedNeg: true, AllowVAE: []string{"ema_vae.pth"}},
	{ID: "seedvr2-7b-official", Family: seedVR2Family7B, MainName: "seedvr2_ema_7b.pth", NeedPos: true, NeedNeg: true, AllowVAE: []string{"ema_vae.pth"}},
	{ID: "seedvr2-7b-sharp-official", Family: seedVR2Family7BSharp, MainName: "seedvr2_ema_7b_sharp.pth", NeedPos: true, NeedNeg: true, AllowVAE: []string{"ema_vae.pth"}},

	{ID: "seedvr-3b-official", Family: seedVRFamily3B, MainName: "seedvr_ema_3b.pth", NeedPos: false, NeedNeg: false, AllowVAE: []string{"ema_vae.pth"}},
}

func seedVRName(c Component) string {
	return strings.ToLower(filepath.Base(c.Name))
}

func seedVRMainProfile(c Component) (seedVRProfile, bool) {
	if c.Format != "pytorch" || c.Ext != ".pth" {
		return seedVRProfile{}, false
	}
	n := seedVRName(c)
	for _, p := range seedVRProfiles {
		if n == strings.ToLower(p.MainName) {
			return p, true
		}
	}
	return seedVRProfile{}, false
}

func seedVRVAEName(c Component) bool {
	if c.Format != "pytorch" || c.Ext != ".pth" {
		return false
	}
	n := seedVRName(c)
	return n == "ema_vae.pth"
}

func seedVRConditioningKind(c Component) string {
	if c.Format != "pytorch" || c.Ext != ".pt" {
		return ""
	}
	switch seedVRName(c) {
	case "pos_emb.pt":
		return "positive"
	case "neg_emb.pt":
		return "negative"
	}
	return ""
}

func seedVRComponentCandidate(c Component) bool {
	if _, ok := seedVRMainProfile(c); ok {
		return true
	}
	return seedVRVAEName(c) || seedVRConditioningKind(c) != ""
}

// refineSeedVRPackage handles the official ByteDance PyTorch layouts before
// generic PyTorch/main-model reasoning.  It deliberately does not accept an
// arbitrary "*.pth + vae + embeddings" folder: similar families are only
// auto-built when the main checkpoint identifies a supported SeedVR lineage.
func refineSeedVRPackage(an *Analysis, root string) bool {
	_ = root
	if an == nil {
		return false
	}

	mainIdx := make([]int, 0, 2)
	var profiles []seedVRProfile
	for i := range an.Components {
		if p, ok := seedVRMainProfile(an.Components[i]); ok {
			mainIdx = append(mainIdx, i)
			profiles = append(profiles, p)
		}
	}
	if len(mainIdx) == 0 {

		return false
	}

	if len(mainIdx) != 1 {
		an.Valid = false
		an.NeedsResolution = true
		an.Runtime = "pytorch"
		an.Kind = "video-restoration-pipeline"
		an.Findings = append(an.Findings, Finding{Error, "SEEDVR_MAIN_AMBIGUOUS", "В каталоге найдено несколько SeedVR/SeedVR2 main-checkpoint вариантов. 3B/7B/7B-Sharp/SeedVR нельзя смешивать в одном .omodel; оставьте один основной checkpoint на комплект."})
		for _, i := range mainIdx {
			c := &an.Components[i]
			c.AlternativeGroup = "seedvr-main-variant"
			c.SelectionReason = "взаимоисключающий main-checkpoint SeedVR-family"
		}
		return true
	}

	profile := profiles[0]
	main := &an.Components[mainIdx[0]]
	setRole(main, RoleMainModel, 100, "seedvr:official-main-name")
	main.Runtime = "pytorch"
	main.RuntimeOwner = "pytorch"
	main.Family = profile.Family
	main.PipelineFamily = strings.ToLower(profile.Family)
	main.PipelineComponent = "restoration-transformer"
	main.Variant = seedVRVariant(profile)

	vaeIdx, posIdx, negIdx := []int{}, []int{}, []int{}
	for i := range an.Components {
		c := &an.Components[i]
		switch {
		case seedVRVAEName(*c):
			vaeIdx = append(vaeIdx, i)
		case seedVRConditioningKind(*c) == "positive":
			posIdx = append(posIdx, i)
		case seedVRConditioningKind(*c) == "negative":
			negIdx = append(negIdx, i)
		}
	}

	if len(vaeIdx) == 1 {
		c := &an.Components[vaeIdx[0]]
		setRole(c, RoleVAE, 100, "seedvr:official-vae-name")
		c.Runtime = "pytorch"
		c.RuntimeOwner = "pytorch"
		c.Family = profile.Family
		c.PipelineFamily = strings.ToLower(profile.Family)
		c.PipelineComponent = "seedvr-causal-vae"
		c.Variant = "fp32"
	} else {
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "SEEDVR_VAE_COUNT", fmt.Sprintf("%s требует ровно один ema_vae.pth; найдено %d.", profile.Family, len(vaeIdx))})
	}

	setCond := func(idxs []int, role, component, code string, required bool) {
		if !required && len(idxs) == 0 {
			return
		}
		if len(idxs) != 1 {
			an.Valid = false
			an.Findings = append(an.Findings, Finding{Error, code, fmt.Sprintf("%s требует ровно один %s; найдено %d.", profile.Family, component, len(idxs))})
			return
		}
		c := &an.Components[idxs[0]]
		setRole(c, role, 100, "seedvr:official-conditioning-name")
		c.Runtime = "pytorch"
		c.RuntimeOwner = "pytorch"
		c.Family = profile.Family
		c.PipelineFamily = strings.ToLower(profile.Family)
		c.PipelineComponent = component
		c.Variant = "fixed"
	}
	setCond(posIdx, RoleConditioningPositive, "positive-conditioning", "SEEDVR_POS_EMB_COUNT", profile.NeedPos)
	setCond(negIdx, RoleConditioningNegative, "negative-conditioning", "SEEDVR_NEG_EMB_COUNT", profile.NeedNeg)

	if !profile.NeedPos {
		for _, i := range append(append([]int{}, posIdx...), negIdx...) {
			c := &an.Components[i]
			c.Selected = false
			c.Role = "ignored"
			c.SelectionReason = "conditioning cache относится к SeedVR2, а не к SeedVR-3B"
		}
	}

	for i := range an.Components {
		c := &an.Components[i]
		if !c.Selected || seedVRComponentCandidate(*c) {
			continue
		}
		low := strings.ToLower(c.Name)
		if low == "requirements.txt" || low == "environment.yml" || low == "environment.yaml" || strings.HasSuffix(low, ".whl") {
			c.Selected = false
			c.Role = "ignored"
			c.SelectionReason = "runtime/training artifact не входит в весовой комплект"
		}
	}

	an.Family = profile.Family
	an.Runtime = "pytorch"
	an.Kind = "video-restoration-pipeline"
	an.PipelineRecipe = profile.ID
	an.PipelineCompatibility = "verified"
	an.PipelineCapabilityContract = "video-restoration;image-restoration;seedvr-lineage"
	an.PipelineExecutorContract = "pytorch:seedvr-native-v1"
	an.SuggestedName = safeName(profile.Family + "-MAX")
	an.Confidence = 98

	for _, c := range an.Components {
		if !c.Selected {
			continue
		}
		if seedVRComponentCandidate(c) {
			continue
		}
		an.Valid = false
		an.Findings = append(an.Findings, Finding{Error, "SEEDVR_FOREIGN_COMPONENT", "В SeedVR-комплекте найден посторонний выбранный файл: " + c.Rel})
	}

	if seedVRPackageComplete(an) {
		an.Findings = append(an.Findings, Finding{Info, "SEEDVR_BUNDLE", fmt.Sprintf("Распознан полный %s PyTorch-комплект: main checkpoint + VAE%s.", profile.Family, seedVRConditioningSuffix(profile))})
	}
	return true
}

func seedVRVariant(p seedVRProfile) string {
	switch p.ID {
	case "seedvr2-7b-sharp-official":
		return "sharp"
	case "seedvr2-7b-official":
		return "7b"
	case "seedvr2-3b-official", "seedvr-3b-official":
		return "3b"
	}
	return "main"
}

func seedVRConditioningSuffix(p seedVRProfile) string {
	if p.NeedPos || p.NeedNeg {
		return " + fixed positive/negative conditioning caches"
	}
	return ""
}

func seedVRAnalysisProfile(an *Analysis) (seedVRProfile, bool) {
	if an == nil {
		return seedVRProfile{}, false
	}
	id := strings.TrimSpace(an.PipelineRecipe)
	for _, p := range seedVRProfiles {
		if id == p.ID {
			return p, true
		}
	}
	return seedVRProfile{}, false
}

func seedVRPackageComplete(an *Analysis) bool {
	p, ok := seedVRAnalysisProfile(an)
	if !ok {
		return true
	}
	main, vae, pos, neg := 0, 0, 0, 0
	for _, c := range an.Components {
		if !c.Selected {
			continue
		}
		switch c.Role {
		case RoleMainModel:
			if _, isSeed := seedVRMainProfile(c); isSeed {
				main++
			}
		case RoleVAE:
			if seedVRVAEName(c) {
				vae++
			}
		case RoleConditioningPositive:
			pos++
		case RoleConditioningNegative:
			neg++
		}
	}
	if main != 1 || vae != 1 {
		return false
	}
	if p.NeedPos && pos != 1 {
		return false
	}
	if p.NeedNeg && neg != 1 {
		return false
	}
	if !p.NeedPos && pos != 0 {
		return false
	}
	if !p.NeedNeg && neg != 0 {
		return false
	}
	return true
}

func verifySeedVRReplay(r *OModelReplayReport, pm *format1Manifest, entries map[string]*zip.File, container io.ReaderAt, containerSize int64) {
	_ = container
	_ = containerSize
	if r == nil || pm == nil || !strings.EqualFold(strings.TrimSpace(pm.KV["runtime"]), "pytorch") {
		return
	}
	family := strings.ToLower(strings.TrimSpace(pm.KV["family"]))
	isSeedVR2 := strings.HasPrefix(family, "seedvr2-")
	isSeedVR1 := strings.HasPrefix(family, "seedvr-") && !isSeedVR2
	if !isSeedVR2 && !isSeedVR1 {
		return
	}

	model, vae, pos, neg := 0, 0, 0, 0
	mainName := ""
	for _, p := range pm.Payloads {
		low := strings.ToLower(p.Name)
		switch p.Role {
		case "model":
			if strings.HasPrefix(low, "seedvr2_ema_") || strings.HasPrefix(low, "seedvr_ema_") {
				model++
				mainName = low
			}
		case "vae":
			if low == "ema_vae.pth" {
				vae++
			}
		case "conditioning_positive":
			if low == "pos_emb.pt" {
				pos++
			}
		case "conditioning_negative":
			if low == "neg_emb.pt" {
				neg++
			}
		}
		if z := entries[strings.ToLower(p.Path)]; z == nil {

			continue
		}
	}

	if model != 1 || vae != 1 {
		r.addFinding(Error, "SEEDVR_REPLAY_CORE", fmt.Sprintf("SeedVR-family пакет требует один main checkpoint и один ema_vae.pth; найдено model=%d vae=%d.", model, vae))
	}
	if isSeedVR2 {
		if pos != 1 || neg != 1 {
			r.addFinding(Error, "SEEDVR2_REPLAY_CONDITIONING", fmt.Sprintf("SeedVR2 пакет требует pos_emb.pt и neg_emb.pt; найдено positive=%d negative=%d.", pos, neg))
		}
		if strings.Contains(family, "3b") && mainName != "seedvr2_ema_3b.pth" {
			r.addFinding(Error, "SEEDVR2_REPLAY_VARIANT", "SeedVR2-3B package family не совпадает с main checkpoint.")
		}
		if strings.Contains(family, "7b-sharp") && mainName != "seedvr2_ema_7b_sharp.pth" {
			r.addFinding(Error, "SEEDVR2_REPLAY_VARIANT", "SeedVR2-7B-Sharp package family не совпадает с main checkpoint.")
		} else if strings.Contains(family, "7b") && !strings.Contains(family, "sharp") && mainName != "seedvr2_ema_7b.pth" {
			r.addFinding(Error, "SEEDVR2_REPLAY_VARIANT", "SeedVR2-7B package family не совпадает с main checkpoint.")
		}
	} else {
		if pos != 0 || neg != 0 {
			r.addFinding(Error, "SEEDVR_REPLAY_CONDITIONING", "SeedVR-3B predecessor не должен содержать SeedVR2 fixed conditioning caches.")
		}
		if mainName != "seedvr_ema_3b.pth" {
			r.addFinding(Error, "SEEDVR_REPLAY_VARIANT", "SeedVR-3B package family не совпадает с main checkpoint.")
		}
	}
}
