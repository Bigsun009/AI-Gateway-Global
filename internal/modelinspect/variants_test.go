package modelinspect

import "testing"

func TestVariantGroupsAndSharedParts(t *testing.T) {
	r := LocalReport{Kind: InspectionPackage, Valid: true, PackageIntegrity: "intact", RuntimeCandidate: "llama.cpp", PrimaryVariant: "f16;fallback=q8;fallback=main", Payloads: []ReplayPayload{{Role: "model", Variant: "q8_0", Size: 60}, {Role: "model", Variant: "f16", Size: 100}, {Role: "mmproj", Variant: "f16", Size: 20}, {Role: "settings", Variant: "main", Size: 5}, {Role: "tokenizer", Variant: "shared", Size: 3}}}
	s := r.Variants()
	if s.Mode != "alternative_sets" || s.Count != 2 || s.Order != "f16, q8_0" || s.SharedBytes != 8 || s.MinPayloadBytes != 68 || s.MaxPayloadBytes != 128 || !s.HintIssue {
		t.Fatal(s)
	} // q8 is not a hyphen prefix of q8_0
	r.PrimaryVariant = "q8_0;fallback=f16"
	s = r.Variants()
	if s.Order != "q8_0, f16" || s.HintIssue {
		t.Fatal(s)
	}
	r.RuntimeCandidate = "stable-diffusion.cpp"
	s = r.Variants()
	if s.Mode != "single_set" || s.Count != 1 || s.MinPayloadBytes != 188 {
		t.Fatal(s)
	}
	r.RuntimeCandidate = "llama.cpp"
	r.Payloads = r.Payloads[1:]
	s = r.Variants()
	if s.Mode != "single_set" || s.SharedBytes != 8 || s.MaxPayloadBytes != 128 {
		t.Fatal(s)
	}
	r.Valid = false
	if r.Variants() != (PackageVariantSummary{}) {
		t.Fatal("invalid package treated as valid")
	}
}
