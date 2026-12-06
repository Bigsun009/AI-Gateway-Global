package service

import (
	"aigateway/internal/core/subengine/telemetry"
	"aigateway/internal/modelinspect"
	"aigateway/internal/toolchain"
	"aigateway/internal/toolpolicy"
	"context"
	"runtime"
	"testing"
	"time"
)

func TestVersionObservation(t *testing.T) {
	for _, tt := range []struct {
		r    toolchain.Result
		want string
	}{{toolchain.Result{Output: "version: 1234 (abcdef12)"}, "version_reported"}, {toolchain.Result{Output: "other"}, "version_unrecognized"}, {toolchain.Result{ExitCode: 1, Output: "version: 1234"}, "exit_failed"}, {toolchain.Result{Truncated: true, Output: "version: 1234"}, "output_truncated"}} {
		v := versionObservation(modelinspect.Fingerprint{}, toolpolicy.Default(), tt.r, time.Now(), time.Second)
		if v.Status != tt.want || v.DurationMS != 1000 || (v.Status != "version_reported" && v.ReportedVersion != "") {
			t.Fatal(v, tt.want)
		}
	}
}
func TestProbeAdmission(t *testing.T) {
	if _, e := ProbeRuntimeVersion(context.Background(), "missing.cfg", "", "", false, nil); e == nil {
		t.Fatal("confirmation bypassed")
	}
	if runtime.GOOS != "windows" {
		if _, e := ProbeRuntimeVersion(context.Background(), "missing.cfg", "", "", true, nil); e == nil {
			t.Fatal("non-Windows probe permitted")
		}
	}
	const gib = uint64(1 << 30)
	for _, tt := range []struct {
		m            *telemetry.Memory
		floor, limit uint32
		want         bool
	}{{nil, 0, 128, false}, {&telemetry.Memory{Total: 8 * gib, Available: 9 * gib}, 0, 128, false}, {&telemetry.Memory{Total: 8 * gib, Available: 2 * gib}, 1024, 1024, false}, {&telemetry.Memory{Total: 8 * gib, Available: 5 * gib}, 1024, 2048, true}} {
		if got := probeMemoryFits(tt.m, tt.floor, tt.limit); got != tt.want {
			t.Fatal(tt, got)
		}
	}
}
