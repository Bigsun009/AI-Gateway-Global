package toolchain

import (
	"aigateway/internal/toolpolicy"
	"context"
	"testing"
)

func TestChecksStopAtUnknownOutcome(t *testing.T) {
	// Exercise the real sequencing function at each possible probe/build/run position.
	for fail := 1; fail <= 18; fail++ {
		l := toolpolicy.Limits{CPUPercent: 12, MemoryMiB: 512, Processes: 3}
		report := SmokeReport{}
		calls, final := 0, false
		work := t.TempDir()
		retain := runChecks(context.Background(), work, work, nil, l, func(n, total int, _ string) { final = final || n == total }, &report, func(_ context.Context, p Probe, _, _ string, _ []string, limits toolpolicy.Limits) Result {
			calls++
			if limits != l {
				t.Fatal("limit changed")
			}
			r := Result{Name: p.Name, Output: "42"}
			if calls == fail {
				r.Error = "job cleanup not confirmed"
			}
			return r
		})
		if !retain || calls != fail || len(report.Results) != fail || report.Passed || final {
			t.Fatalf("position %d: calls %d, passed %v, retain %v, final %v", fail, calls, report.Passed, retain, final)
		}
	}
}

func TestChecksDefiniteNonzeroExitIsNotUnknown(t *testing.T) {
	report := SmokeReport{}
	calls := 0
	work := t.TempDir()
	retain := runChecks(context.Background(), work, work, nil, toolpolicy.Default(), nil, &report, func(_ context.Context, p Probe, _, _ string, _ []string, _ toolpolicy.Limits) Result {
		calls++
		return Result{Name: p.Name, ExitCode: 1}
	})
	if retain || report.Passed || calls != len(probes) {
		t.Fatal(retain, report, calls)
	}
}
