package modelregistry

import (
	"aigateway/internal/modelinspect"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sample(path string) (modelinspect.Fingerprint, modelinspect.LocalReport) {
	return modelinspect.Fingerprint{SHA256: strings.Repeat("a", 64), Size: 123}, modelinspect.LocalReport{Path: path, Kind: modelinspect.InspectionFile, Valid: true, StructuralStatus: "identified", RuntimeQualification: "not_tested", PackageIntegrity: "not_checked", TrustedProvenance: "not_established", RuntimeCandidate: "llama.cpp"}
}
func TestPersistenceStableIDAndCorruption(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "Модель.gguf")
	fp, report := sample(p)
	r, e := Open(d)
	if e != nil {
		t.Fatal(e)
	}
	a, e := r.Upsert(p, "", fp, report)
	if e != nil {
		t.Fatal(e)
	}
	r, e = Open(d)
	if e != nil {
		t.Fatal(e)
	}
	b, e := r.Upsert(p, "", fp, report)
	if e != nil || a.ID != b.ID || len(r.Snapshot().Models) != 1 {
		t.Fatal(a, b, e)
	}
	snap := r.Snapshot()
	snap.Models[0].ID = "modified"
	if _, ok := r.Find(a.ID); !ok {
		t.Fatal("snapshot alias")
	}
	file := filepath.Join(d, fileName)
	raw, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	raw[20] ^= 1
	if e = os.WriteFile(file, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = Open(d); e == nil {
		t.Fatal("corruption accepted")
	}
	after, _ := os.ReadFile(file)
	if string(after) != string(raw) {
		t.Fatal("corrupt file rewritten")
	}
}
func TestCapacityAndInvalidTrust(t *testing.T) {
	d := t.TempDir()
	r, e := Open(d)
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < MaxModels; i++ {
		p := filepath.Join(d, fmt.Sprintf("%d.gguf", i))
		fp, report := sample(p)
		r.data.Models = append(r.data.Models, Entry{ID: fmt.Sprintf("%032x", i+1), Path: p, Fingerprint: fp, ParserRevision: ParserRevision, InspectedAt: time.Now(), Summary: Summary{Kind: report.Kind, StructuralStatus: "identified", RuntimeQualification: "not_tested", PackageIntegrity: "not_checked", TrustedProvenance: "not_established"}})
	}
	if e = validate(r.data); e != nil {
		t.Fatal(e)
	}
	if e = r.CanRegister(filepath.Join(d, "extra.gguf")); e == nil {
		t.Fatal("capacity bypass")
	}
	if e = r.CanRegister(r.data.Models[0].Path); e != nil {
		t.Fatal(e)
	}
	r.data.Models[1].ID = r.data.Models[0].ID
	if validate(r.data) == nil {
		t.Fatal("duplicate ID accepted")
	}
	r.data.Models[1].ID = fmt.Sprintf("%032x", 2)
	r.data.Models[1].Summary.RuntimeQualification = "qualified"
	if validate(r.data) == nil {
		t.Fatal("unverified runtime promoted")
	}
}
func TestNoncanonicalAndOversizeCatalog(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, fileName)
	payload := json.RawMessage(`{"version":1,"version":1,"models":[]}`)
	b, e := json.Marshal(envelope{payload, fmt.Sprintf("%x", sha256.Sum256(payload))})
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(p, b, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = Open(d); e == nil {
		t.Fatal("duplicate field accepted")
	}
	if e = os.Truncate(p, MaxBytes+1); e != nil {
		t.Fatal(e)
	}
	if _, e = Open(d); e == nil {
		t.Fatal("oversize accepted")
	}
}

func TestPinnedProvenanceCannotDisappear(t *testing.T) {
	d := t.TempDir()
	r, e := Open(d)
	if e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(d, "model.omodel")
	fp, report := sample(p)
	report.Kind = modelinspect.InspectionPackage
	report.PackageIntegrity = "intact"
	report.ContainerSHA256 = fp.SHA256
	report.TrustedProvenance = "verified"
	a, e := r.Upsert(p, fp.SHA256, fp, report)
	if e != nil {
		t.Fatal(e)
	}
	report.TrustedProvenance = "not_established"
	if _, e = r.Upsert(p, "", fp, report); e == nil {
		t.Fatal("pin removed")
	}
	b, _ := r.Find(a.ID)
	if b.ExpectedSHA256 != fp.SHA256 {
		t.Fatal(b)
	}
}

func TestLegacyCompositionOmitted(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "old.gguf")
	fp, report := sample(p)
	r, e := Open(d)
	if e != nil {
		t.Fatal(e)
	}
	v, e := r.Upsert(p, "", fp, report)
	if e != nil {
		t.Fatal(e)
	}
	v.ParserRevision = "M3.14.1-registry-1"
	v.Summary.Composition = modelinspect.Composition{}
	legacy := Snapshot{Version: 1, Models: []Entry{v}}
	b, e := json.Marshal(legacy)
	if e != nil || strings.Contains(string(b), "composition") {
		t.Fatal(string(b), e)
	}
	if e = saveCatalog(d, fileName, "legacy.tmp", MaxBytes, legacy); e != nil {
		t.Fatal(e)
	}
	r, e = Open(d)
	if e != nil || r.Snapshot().Models[0].ID != v.ID {
		t.Fatal(e)
	}
}
