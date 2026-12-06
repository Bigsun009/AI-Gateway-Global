package modelregistry

import (
	"aigateway/internal/modelinspect"
	"aigateway/internal/toolpolicy"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVersionEvidencePreservesLegacyCatalog(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	e := RuntimeEntry{ID: strings.Repeat("a", 32), Path: filepath.Join(dir, "llama.exe"), Family: "llama.cpp", Platform: "windows/amd64", Fingerprint: modelinspect.Fingerprint{SHA256: strings.Repeat("b", 64), Size: 100}, ProbeRevision: RuntimeRevision, ObservedAt: now, Qualification: "not_tested"}
	if err := saveCatalog(dir, runtimeFile, "runtimes.v1.tmp", MaxRuntimeCatalogBytes, RuntimeSnapshot{1, []RuntimeEntry{e}}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, runtimeFile))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(before, []byte("version_probe")) {
		t.Fatal("legacy schema changed")
	}
	r, err := OpenRuntimes(dir)
	if err != nil {
		t.Fatal(err)
	}
	v := VersionEvidence{Revision: VersionProbeRevision, ObservedAt: now.Add(time.Second), Binary: e.Fingerprint, Status: "version_reported", ReportedVersion: "1234 (abcdef12)", DurationMS: 20, Limits: toolpolicy.Default()}
	bad := v
	bad.Binary.SHA256 = strings.Repeat("c", 64)
	if _, err = r.RecordVersionProbe(e.ID, bad); err == nil {
		t.Fatal("wrong fingerprint accepted")
	}
	bad = v
	bad.ReportedVersion = "arbitrary/private/path"
	if _, err = r.RecordVersionProbe(e.ID, bad); err == nil {
		t.Fatal("unbounded version accepted")
	}
	if _, err = r.RecordVersionProbe(e.ID, v); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filepath.Join(dir, runtimeFile))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("legacy registry rewritten", err)
	}
	r, err = OpenRuntimes(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := r.Find(e.ID)
	if got.VersionProbe != v || got.Qualification != "not_tested" {
		t.Fatal(got)
	}
	// Changing the registration (even with identical binary) invalidates evidence.
	e.ObservedAt = now.Add(2 * time.Second)
	if err = saveCatalog(dir, runtimeFile, "runtimes.v1.tmp", MaxRuntimeCatalogBytes, RuntimeSnapshot{1, []RuntimeEntry{e}}); err != nil {
		t.Fatal(err)
	}
	r, err = OpenRuntimes(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, _ = r.Find(e.ID)
	if got.VersionProbe != (VersionEvidence{}) {
		t.Fatal("stale evidence reused")
	}
	// Corruption fails closed without altering the legacy registry.
	if err = os.WriteFile(filepath.Join(dir, runtimeProbeFile), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenRuntimes(dir); err == nil {
		t.Fatal("corruption ignored")
	}
}

func TestReportedLlamaVersion(t *testing.T) {
	for input, want := range map[string]string{"version: 1234 (abcdef12)\n": "1234 (abcdef12)", "log\r\nversion: b999\r\nother": "b999", "version: path/private": "", "version: 1234 extra": "", "version: 1234 (xxyyzz)": ""} {
		if got := ReportedLlamaVersion(input); got != want {
			t.Errorf("%q: %q != %q", input, got, want)
		}
	}
}
