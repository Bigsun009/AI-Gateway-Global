// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"path/filepath"
	"testing"
)

func hasFindingCode(findings []Finding, code string) bool {
	for _, f := range findings {
		if f.Code == code {
			return true
		}
	}
	return false
}

func makeDecisionFixture(t *testing.T, decisionType string, withSystemOne bool, misleadingIdentity bool) string {
	t.Helper()
	d := t.TempDir()
	name := "Julia-1-Q8_0.gguf"
	modelName := "Julia-1"
	if misleadingIdentity {
		name = "Embedding-Reranker-Decision-Q8_0.gguf"
		modelName = "Embedding Reranker Decision"
	}
	p := filepath.Join(d, name)
	meta := map[string]string{
		"modern-bert.decision.type": decisionType,
		"modern-bert.pooling_type":  "mean",
	}
	if withSystemOne {
		meta["tokenizer.chat_template.systemone"] = "{{ messages }}"
	}
	fakeGGUFWithMetadata(t, p, modelName, "modern-bert", "model", 16, meta)
	return p
}

func TestDecisionCapabilityVersionGates(t *testing.T) {
	for _, typ := range []string{"openjev", "lev", "kev", "laya"} {
		cap, err := decisionCapabilityForType(typ, 29818)
		if err != nil {
			t.Fatalf("%s must be supported at PR #29818: %v", typ, err)
		}
		if cap.RequiredPR != 29818 || cap.Endpoint != "/v1/systemone" {
			t.Fatalf("bad capability for %s: %+v", typ, cap)
		}
	}
	if _, err := decisionCapabilityForType("clef", 29818); err == nil {
		t.Fatal("Clef must be rejected below PR #29831")
	}
	cap, err := decisionCapabilityForType("clef", 29831)
	if err != nil || cap.RequiredPR != 29831 {
		t.Fatalf("Clef must be supported at PR #29831: cap=%+v err=%v", cap, err)
	}
	if _, err := decisionCapabilityForType("vllm-d3", 29831); err == nil {
		t.Fatal("vllm-d3 must be rejected below PR #30383")
	}
	cap, err = decisionCapabilityForType("vllm-d3", 30383)
	if err != nil || cap.RequiredPR != 30383 || cap.Endpoint != "/v1/systemone" {
		t.Fatalf("vllm-d3 must be supported at PR #30383: cap=%+v err=%v", cap, err)
	}
	if _, err := decisionCapabilityForType("nimble", 30383); err == nil {
		t.Fatal("newer/unknown decision.type must fail closed at the accepted baseline")
	}
}

func TestClefSingletonUsesPR29831Gate(t *testing.T) {
	p := makeDecisionFixture(t, "clef", true, false)
	an, err := NewApp().AnalyzeDeterministic(p)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || len(an.Components) != 1 {
		t.Fatalf("Clef must be valid at accepted baseline: %+v", an.Findings)
	}
	if got := an.Components[0].DecisionRequiredPR; got != 29831 {
		t.Fatalf("Clef required PR=%d, want 29831", got)
	}
}

func TestUnsupportedDecisionTypeFailsClosed(t *testing.T) {
	p := makeDecisionFixture(t, "nimble", true, false)
	an, err := NewApp().AnalyzeDeterministic(p)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid {
		t.Fatalf("unsupported newer decision.type must be rejected: %+v", an.Findings)
	}
	if !hasFindingCode(an.Findings, "DECISION_TYPE_UNSUPPORTED") || !hasFindingCode(an.Findings, "DECISION_SINGLE_UNPROVEN") {
		t.Fatalf("expected fail-closed decision findings: %+v", an.Findings)
	}
}

func TestDecisionWithoutSystemOneTemplateFailsClosed(t *testing.T) {
	p := makeDecisionFixture(t, "laya", false, false)
	an, err := NewApp().AnalyzeDeterministic(p)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid {
		t.Fatalf("decision model without systemone template must be rejected: %+v", an.Findings)
	}
	if !hasFindingCode(an.Findings, "DECISION_SYSTEMONE_TEMPLATE") {
		t.Fatalf("missing DECISION_SYSTEMONE_TEMPLATE: %+v", an.Findings)
	}
}

func TestEmbeddingGGUFDoesNotBecomeDecisionWithoutDecisionType(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "Qwen3-Embedding-0.6B-Q8_0.gguf")
	fakeGGUFWithMetadata(t, p, "Qwen3 Embedding 0.6B", "qwen3", "model", 16, map[string]string{
		"qwen3.pooling_type": "mean",
	})
	an, err := NewApp().AnalyzeDeterministic(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(an.Components) != 1 {
		t.Fatalf("want one component, got %d", len(an.Components))
	}
	c := an.Components[0]
	if c.Role == RoleDecisionModel || c.DecisionType != "" {
		t.Fatalf("ordinary embedding model must not become decision: %+v", c)
	}
	if standalonePackable(c) {
		t.Fatal("ordinary embedding model must never qualify for singleton packaging")
	}
}
