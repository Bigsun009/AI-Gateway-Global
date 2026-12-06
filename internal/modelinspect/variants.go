package modelinspect

import (
	"strings"
)

// PackageVariantSummary adapts OmniLoom 2.0.1 internal/models/omodel
// modelVariants, Payloads, Choices and parsePlan. It is an informational
// summary of manifest groups, never a proof that a combination can execute.
// A variant is NOT synonymous with a model: non-model groups are shared.
type PackageVariantSummary struct {
	Mode            string `json:"mode,omitempty"`
	Count           int    `json:"count,omitempty"`
	Order           string `json:"order,omitempty"`
	SharedBytes     uint64 `json:"shared_bytes,omitempty"`
	MinPayloadBytes uint64 `json:"min_payload_bytes,omitempty"`
	MaxPayloadBytes uint64 `json:"max_payload_bytes,omitempty"`
	HintIssue       bool   `json:"hint_issue,omitempty"`
	Truncated       bool   `json:"truncated,omitempty"`
}

func (r LocalReport) Variants() PackageVariantSummary {
	if r.Kind != InspectionPackage || !r.Valid || r.PackageIntegrity != "intact" || len(r.Payloads) == 0 || len(r.Payloads) > 1024 {
		return PackageVariantSummary{}
	}
	groups := map[string]uint64{}
	models := map[string]bool{}
	sequence := []string{}
	var total uint64
	for _, p := range r.Payloads {
		if !manifestTokenRE.MatchString(p.Variant) || p.Size < 0 || uint64(p.Size) > ^uint64(0)-total {
			return PackageVariantSummary{}
		}
		if _, ok := groups[p.Variant]; !ok {
			sequence = append(sequence, p.Variant)
		}
		groups[p.Variant] += uint64(p.Size)
		total += uint64(p.Size)
		if p.Role == "model" {
			models[p.Variant] = true
		}
	}
	if total == 0 {
		return PackageVariantSummary{}
	}
	s := PackageVariantSummary{Mode: "single_set", Count: 1, MinPayloadBytes: total, MaxPayloadBytes: total}
	if r.RuntimeCandidate == "stable-diffusion.cpp" || len(models) == 0 {
		return s
	}
	for _, v := range sequence {
		if !models[v] {
			s.SharedBytes += groups[v]
		}
	}
	if len(models) == 1 {
		return s
	}
	s.Mode = "alternative_sets"
	s.Count = len(models)
	s.MinPayloadBytes = total
	s.MaxPayloadBytes = 0
	for v := range models {
		n := groups[v] + s.SharedBytes
		s.MinPayloadBytes = min(s.MinPayloadBytes, n)
		s.MaxPayloadBytes = max(s.MaxPayloadBytes, n)
	}
	taken := map[string]bool{}
	order := []string{}
	add := func(v string) {
		if models[v] && !taken[v] {
			taken[v] = true
			order = append(order, v)
		}
	}
	resolve := func(v string) string {
		if _, ok := groups[v]; ok {
			return v
		}
		found := ""
		if v == "" {
			return ""
		}
		for _, g := range sequence {
			if strings.HasPrefix(g, v+"-") {
				if found != "" {
					return ""
				}
				found = g
			}
		}
		return found
	}
	if len(r.PrimaryVariant) > 4096 {
		s.HintIssue = true
	} else {
		steps := strings.Split(r.PrimaryVariant, ";")
		primary, fallback := []string{}, []string{}
		for _, tok := range steps {
			tok = strings.TrimSpace(tok)
			key, val, has := strings.Cut(tok, "=")
			if !has {
				val = key
				key = ""
			}
			key = strings.TrimSpace(key)
			v := resolve(strings.TrimSpace(val))
			if v == "" {
				s.HintIssue = true
				continue
			}
			switch key {
			case "":
				primary = append(primary, v)
			case "fallback":
				fallback = append(fallback, v)
			}
		}
		for _, v := range primary {
			add(v)
		}
		for _, v := range fallback {
			add(v)
		}
	}
	for _, v := range sequence {
		add(v)
	}
	for _, v := range order {
		extra := v
		if s.Order != "" {
			extra = ", " + v
		}
		if len(s.Order)+len(extra) > 512 {
			s.Truncated = true
			break
		}
		s.Order += extra
	}
	return s
}
