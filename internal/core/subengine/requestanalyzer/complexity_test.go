package requestanalyzer

import (
	"context"
	"strings"
	"testing"
)

func TestComplexityProfile(t *testing.T) {
	for _, c := range []struct {
		text    string
		tier    ComplexityTier
		intent  Intent
		noBuild bool
	}{
		{"Привет", ComplexitySimple, Unknown, false},
		{"Что такое Go?", ComplexitySimple, Consult, false},
		{"Build the project", ComplexitySimple, Build, false},
		{"Исправь код и собери программу на Go", ComplexityMedium, Complex, false},
		{"Проанализируй архитектуру и сравни протокол и обоснуй синхронизацию", ComplexityReasoning, Unknown, false},
		{"Не собирай проект", ComplexitySimple, Unknown, true},
		{"Покажи `go build`", ComplexityUnknown, Unknown, false},
	} {
		r := (Analyzer{}).Analyze(context.Background(), Input{Text: c.text})
		if r.Complexity.Tier != c.tier || r.Intent != c.intent || r.NoBuild != c.noBuild {
			t.Errorf("%q: %+v", c.text, r)
		}
	}
}
func TestComplexityBounds(t *testing.T) {
	a := Analyzer{}
	for _, text := range []string{"gopher decoder buildable", "build build build build build build", strings.Repeat("architecture ", 200), strings.Repeat("a", MaxInputBytes+1), string([]byte{0xff})} {
		r := a.Analyze(context.Background(), Input{Text: text})
		p := r.Complexity
		if p.Score < -3 || p.Score > 17 || p.Code > 3 || p.Technical > 3 || p.Reasoning > 3 {
			t.Fatal(p)
		}
	}
	r := a.Analyze(context.Background(), Input{Text: "gopher decoder buildable"})
	if r.Complexity.Code != 0 {
		t.Fatal(r)
	}
	r = a.Analyze(context.Background(), Input{Text: "build build build build build build"})
	if r.Complexity.Code != 1 {
		t.Fatal(r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r = a.Analyze(ctx, Input{Text: "build project"})
	if r.Complexity.Tier != ComplexityUnknown || r.Reason != Cancelled {
		t.Fatal(r)
	}
}
