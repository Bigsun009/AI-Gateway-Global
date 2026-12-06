package canonical_test

import (
	"aigateway/internal/adapter/canonical"
	"aigateway/internal/core/subengine/requestanalyzer"
	"context"
	"testing"
)

func TestCommonAnalyzerInput(t *testing.T) {
	chat := []byte(`{"model":"m","messages":[{"role":"system","content":"Do not confuse system text with the user request. Build compile test."},{"role":"user","content":"Собери программу на Go"}]}`)
	responses := []byte(`{"model":"m","store":false,"input":[{"role":"system","content":"Do not confuse system text with the user request. Build compile test."},{"role":"user","content":"Собери программу на Go"}]}`)
	a, e := canonical.DecodeChat(chat)
	if e != nil {
		t.Fatal(e)
	}
	b, e := canonical.DecodeResponses(responses)
	if e != nil {
		t.Fatal(e)
	}
	engine := requestanalyzer.Analyzer{}
	var results []requestanalyzer.Result
	for _, r := range []canonical.Request{a, b} {
		s, ok := r.LatestUser()
		if !ok {
			t.Fatal("missing user text")
		}
		results = append(results, engine.Analyze(context.Background(), requestanalyzer.Input{Text: s}))
	}
	if results[0] != results[1] || results[0].Intent != requestanalyzer.Build || results[0].Contours != requestanalyzer.SDK {
		t.Fatal(results)
	}
}
