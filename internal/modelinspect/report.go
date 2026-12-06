package modelinspect

import "unicode/utf8"

// LocalReport is the bounded operator projection, not a model registry or a
// runtime load certificate. Raw tokenizer arrays and tensor tables are never
// serialized to the console.
type LocalReport struct {
	MemoryProfile        MemoryProfile   `json:"memory_profile,omitzero"`
	SourceVersion        string          `json:"source_version"`
	Kind                 InspectionKind  `json:"kind"`
	Path                 string          `json:"path"`
	Family               string          `json:"family"`
	ModelKind            string          `json:"model_kind,omitempty"`
	RuntimeCandidate     string          `json:"runtime_candidate"`
	RuntimeQualification string          `json:"runtime_qualification"`
	StructuralStatus     string          `json:"structural_status"`
	TrustedProvenance    string          `json:"trusted_provenance"`
	PackageIntegrity     string          `json:"package_integrity"`
	Valid                bool            `json:"valid"`
	PrimaryVariant       string          `json:"primary_variant,omitempty"`
	PackageID            string          `json:"package_id,omitempty"`
	ContainerSHA256      string          `json:"container_sha256,omitempty"`
	Payloads             []ReplayPayload `json:"payloads,omitempty"`
	Architecture         string          `json:"architecture,omitempty"`
	TensorCount          *uint64         `json:"tensor_count,omitempty"`
	MetadataCount        *uint64         `json:"metadata_count,omitempty"`
	Quant                string          `json:"quant,omitempty"`
	IntegratedMTP        bool            `json:"integrated_mtp,omitempty"`
	SpeculativeType      string          `json:"speculative_type,omitempty"`
	Role                 string          `json:"role,omitempty"`
	DecisionType         string          `json:"decision_type,omitempty"`
	DecisionEndpoint     string          `json:"decision_endpoint,omitempty"`
	DecisionRequiredPR   int             `json:"decision_required_pr,omitempty"`
	Findings             []Finding       `json:"findings"`
	FindingCount         int             `json:"finding_count"`
	Truncated            bool            `json:"truncated"`
}

func (r LocalReport) Accepted() bool { return r.Valid && r.TrustedProvenance != "failed" }
func (i Inspection) Report() LocalReport {
	r := LocalReport{SourceVersion: i.SourceVersion, Kind: i.Kind, PackageIntegrity: "not_checked", RuntimeQualification: "not_tested", TrustedProvenance: "not_established", StructuralStatus: "invalid", Findings: []Finding{}}
	clip := func(s string, n int) string {
		if len(s) <= n {
			return s
		}
		r.Truncated = true
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		return s[:n]
	}
	var findings []Finding
	if p := i.Package; p != nil {
		r.Path = p.Path
		r.Family = clip(p.Family, 512)
		r.RuntimeCandidate = p.RuntimeCandidate
		r.RuntimeQualification = p.RuntimeQualification
		r.StructuralStatus = p.StructuralStatus
		r.TrustedProvenance = p.TrustedProvenance
		r.PackageIntegrity = p.PackageIntegrity
		r.Valid = p.Verdict == ReplayIntact
		r.PackageID = p.PackageID
		r.PrimaryVariant = clip(p.PrimaryVariant, 4097)
		r.ContainerSHA256 = p.ContainerSHA256
		r.Payloads = make([]ReplayPayload, 0, len(p.Payloads))
		for _, v := range p.Payloads {
			v.Name = clip(v.Name, 512)
			r.Payloads = append(r.Payloads, v)
		}
		findings = p.Findings
	} else if a := i.Analysis; a != nil {
		r.Path = a.Source
		r.Family = clip(a.Family, 512)
		r.ModelKind = a.Kind
		r.RuntimeCandidate = a.RuntimeCandidate
		r.RuntimeQualification = a.RuntimeQualification
		r.StructuralStatus = a.StructuralStatus
		r.TrustedProvenance = a.TrustedProvenance
		r.Valid = a.Valid
		findings = a.Findings
		if len(a.Components) == 1 {
			c := a.Components[0]
			r.Role = c.Role
			r.IntegratedMTP = c.IntegratedMTP
			r.SpeculativeType = c.SpeculativeType
			r.Quant = c.Quant
			r.DecisionType = clip(c.DecisionType, 128)
			r.DecisionEndpoint = clip(c.DecisionEndpoint, 128)
			r.DecisionRequiredPR = c.DecisionRequiredPR
			if g := c.GGUF; g != nil {
				r.Architecture = clip(g.Architecture, 512)
				r.MemoryProfile = memoryProfile(g, c.IntegratedMTP)
				n, k := g.TensorCount, g.KVCount
				r.TensorCount = &n
				r.MetadataCount = &k
			}
		}
	}
	r.FindingCount = len(findings)
	// Errors first, then warnings and informational notes, preserving order
	// within each severity. Truncation does not alter the underlying verdict.
	for _, severity := range []Severity{Error, Warning, Info} {
		for _, f := range findings {
			if f.Severity != severity {
				continue
			}
			if len(r.Findings) >= 64 {
				r.Truncated = true
				break
			}
			f.Message = clip(f.Message, 1024)
			r.Findings = append(r.Findings, f)
		}
	}
	return r
}
