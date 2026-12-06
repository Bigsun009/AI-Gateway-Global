// Package modelregistry owns bounded local metadata only. The caller must hold
// the service's exclusive state-directory owner lock, even for read operations.
package modelregistry

import (
	"aigateway/internal/durable"
	"aigateway/internal/modelinspect"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const MaxModels = 128
const MaxBytes = 4 << 20

// This identifier must change whenever parser semantics affecting cached
// summaries change, independently of the upstream recipe version.
const ParserRevision = "M3.14.26-registry-3"
const fileName = "models.v1.json"

// Only a failure at/after replacement can have published a new catalog.
var ErrPublicationUnknown = errors.New("исход публикации каталога не подтверждён")

type Summary struct {
	Variants             modelinspect.PackageVariantSummary `json:"variants,omitzero"`
	MemoryProfile        modelinspect.MemoryProfile         `json:"memory_profile,omitzero"`
	Composition          modelinspect.Composition           `json:"composition,omitzero"`
	Family               string                             `json:"family"`
	Kind                 modelinspect.InspectionKind        `json:"kind"`
	Architecture         string                             `json:"architecture,omitempty"`
	RuntimeCandidate     string                             `json:"runtime_candidate"`
	RuntimeQualification string                             `json:"runtime_qualification"`
	PackageIntegrity     string                             `json:"package_integrity"`
	TrustedProvenance    string                             `json:"trusted_provenance"`
	StructuralStatus     string                             `json:"structural_status"`
}
type Entry struct {
	ID             string                   `json:"id"`
	Path           string                   `json:"path"`
	Fingerprint    modelinspect.Fingerprint `json:"fingerprint"`
	ExpectedSHA256 string                   `json:"expected_sha256,omitempty"`
	ParserRevision string                   `json:"parser_revision"`
	InspectedAt    time.Time                `json:"inspected_at"`
	Summary        Summary                  `json:"summary"`
}
type Snapshot struct {
	Version int     `json:"version"`
	Models  []Entry `json:"models"`
}
type envelope struct {
	Payload json.RawMessage `json:"payload"`
	SHA256  string          `json:"sha256"`
}
type Registry struct {
	dir    string
	data   Snapshot
	failed bool
}

func hexID(s string, n int) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == n && strings.ToLower(s) == s
}
func validEntry(e Entry) bool {
	if !hexID(e.ID, 16) || modelinspect.ValidateRegistryPath(e.Path) != nil || !hexID(e.Fingerprint.SHA256, 32) || e.Fingerprint.Size <= 0 || e.InspectedAt.IsZero() || len(e.ParserRevision) == 0 || len(e.ParserRevision) > 128 {
		return false
	}
	if e.ExpectedSHA256 != "" && (!hexID(e.ExpectedSHA256, 32) || e.ExpectedSHA256 != e.Fingerprint.SHA256) {
		return false
	}
	s := e.Summary
	v := s.Variants
	if len(v.Order) > 512 || !utf8.ValidString(v.Order) || v.Count < 0 || v.Count > 1024 || v.MinPayloadBytes > v.MaxPayloadBytes || v.MaxPayloadBytes > uint64(e.Fingerprint.Size) || v.SharedBytes > v.MinPayloadBytes {
		return false
	}
	if v.Mode != "" && (s.Kind != modelinspect.InspectionPackage || v.Mode != "single_set" && v.Mode != "alternative_sets" || v.Count == 0 || v.MinPayloadBytes == 0 || v.Mode == "single_set" && v.Count != 1 || v.Mode == "alternative_sets" && v.Count < 2) {
		return false
	}
	if v.Mode == "" && v != (modelinspect.PackageVariantSummary{}) {
		return false
	}
	if len(s.Composition.Roles) > 512 || !utf8.ValidString(s.Composition.Roles) || len(s.Composition.Speculative) > 64 || s.Composition.Components < 0 || s.Composition.Components > 1024 {
		return false
	}
	for _, v := range []string{s.Family, s.Architecture, s.RuntimeCandidate, s.StructuralStatus, s.PackageIntegrity, s.TrustedProvenance} {
		if len(v) > 512 || !utf8.ValidString(v) {
			return false
		}
	}
	if s.RuntimeQualification != "not_tested" || s.StructuralStatus != "identified" {
		return false
	}
	ext := strings.ToLower(filepath.Ext(e.Path))
	if ext == ".omodel" {
		if s.Kind != modelinspect.InspectionPackage || s.PackageIntegrity != "intact" {
			return false
		}
		if e.ExpectedSHA256 != "" {
			return s.TrustedProvenance == "verified"
		}
		return s.TrustedProvenance == "not_established"
	}
	return s.Kind == modelinspect.InspectionFile && s.PackageIntegrity == "not_checked" && e.ExpectedSHA256 == "" && s.TrustedProvenance == "not_established"
}
func validate(s Snapshot) error {
	if s.Version != 1 || s.Models == nil || len(s.Models) > MaxModels {
		return fmt.Errorf("недопустимая версия или размер каталога моделей")
	}
	ids, paths := map[string]bool{}, map[string]bool{}
	for _, e := range s.Models {
		if !validEntry(e) || ids[e.ID] || paths[e.Path] {
			return fmt.Errorf("недопустимая запись каталога моделей")
		}
		ids[e.ID] = true
		paths[e.Path] = true
	}
	return nil
}
func strict(raw []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	var tail any
	if d.Decode(&tail) != io.EOF {
		return fmt.Errorf("лишние данные в каталоге")
	}
	return nil
}
func Open(dir string) (*Registry, error) {
	r := &Registry{dir: dir, data: Snapshot{1, []Entry{}}}
	if e := readCatalog(dir, fileName, MaxBytes, &r.data); e != nil {
		return nil, e
	}
	if e := validate(r.data); e != nil {
		return nil, e
	}
	return r, nil
}

// Both local catalogs share canonical checksum validation and bounded reads.
func readCatalog(dir, name string, limit int, dst any) error {
	p := filepath.Join(dir, name)
	st, e := os.Lstat(p)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	if !st.Mode().IsRegular() || st.Size() > int64(limit) {
		return fmt.Errorf("недопустимый файл каталога моделей")
	}
	f, e := os.Open(p)
	if e != nil {
		return e
	}
	defer f.Close()
	opened, e := f.Stat()
	if e != nil {
		return e
	}
	if !os.SameFile(st, opened) || !opened.Mode().IsRegular() {
		return fmt.Errorf("каталог изменился при открытии")
	}
	raw, e := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if e != nil {
		return e
	}
	if len(raw) > limit || !utf8.Valid(raw) {
		return fmt.Errorf("каталог моделей превышает лимит или не UTF-8")
	}
	var env envelope
	if e = strict(raw, &env); e != nil {
		return e
	}
	if fmt.Sprintf("%x", sha256.Sum256(env.Payload)) != env.SHA256 {
		return fmt.Errorf("контрольная сумма каталога моделей не совпадает; файл сохранён")
	}
	if e = strict(env.Payload, dst); e != nil {
		return e
	}
	// Enforce the single canonical encoding produced by save. Reject duplicate
	// fields, alternate encodings and manual edits rather than silently merging.
	canonical, e := json.Marshal(dst)
	if e != nil || !bytes.Equal(canonical, env.Payload) {
		return fmt.Errorf("неканонический каталог моделей")
	}
	outer, e := json.Marshal(env)
	if e != nil || !bytes.Equal(outer, bytes.TrimSpace(raw)) {
		return fmt.Errorf("неканоническая оболочка каталога")
	}
	return nil
}
func (r *Registry) Snapshot() Snapshot { return Snapshot{1, append([]Entry{}, r.data.Models...)} }
func (r *Registry) Find(id string) (Entry, bool) {
	for _, e := range r.data.Models {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}
func (r *Registry) ByPath(path string) (Entry, bool) {
	for _, e := range r.data.Models {
		if e.Path == path {
			return e, true
		}
	}
	return Entry{}, false
}
func (r *Registry) CanRegister(path string) error {
	if r.failed {
		return fmt.Errorf("каталог требует повторного открытия")
	}
	if _, ok := r.ByPath(path); !ok && len(r.data.Models) >= MaxModels {
		return fmt.Errorf("каталог моделей заполнен")
	}
	return modelinspect.ValidateRegistryPath(path)
}

// Upsert is called only after a successful bound inspection. No implicit
// eviction, path deletion or trust promotion. Same normalized path retains ID.
func (r *Registry) Upsert(path, expected string, fp modelinspect.Fingerprint, report modelinspect.LocalReport) (Entry, error) {
	if e := r.CanRegister(path); e != nil {
		return Entry{}, e
	}
	if !report.Accepted() || report.Path != path || report.RuntimeQualification != "not_tested" || report.Kind == modelinspect.InspectionPackage && report.ContainerSHA256 != fp.SHA256 {
		return Entry{}, fmt.Errorf("отчёт не соответствует файлу")
	}
	old, exists := r.ByPath(path)
	if exists && old.ExpectedSHA256 != "" && expected == "" {
		return Entry{}, fmt.Errorf("нельзя неявно снять закреплённый SHA-256")
	}
	id := old.ID
	if !exists {
		var b [16]byte
		if _, e := rand.Read(b[:]); e != nil {
			return Entry{}, e
		}
		id = hex.EncodeToString(b[:])
	}
	entry := Entry{id, path, fp, expected, ParserRevision, time.Now().UTC(), Summary{Variants: report.Variants(), MemoryProfile: report.MemoryProfile, Composition: report.Composition(), Family: report.Family, Kind: report.Kind, Architecture: report.Architecture, RuntimeCandidate: report.RuntimeCandidate, RuntimeQualification: "not_tested", PackageIntegrity: report.PackageIntegrity, TrustedProvenance: report.TrustedProvenance, StructuralStatus: report.StructuralStatus}}
	next := r.Snapshot()
	if exists {
		for i, e := range next.Models {
			if e.ID == id {
				next.Models[i] = entry
				break
			}
		}
	} else {
		next.Models = append(next.Models, entry)
	}
	if e := validate(next); e != nil {
		return Entry{}, e
	}
	if e := r.save(next); e != nil {
		r.failed = true
		return Entry{}, e
	}
	r.data = next
	return entry, nil
}
func (r *Registry) save(s Snapshot) error {
	return saveCatalog(r.dir, fileName, "models.v1.tmp", MaxBytes, s)
}
func saveCatalog(dir, name, temp string, limit int, s any) error {
	payload, e := json.Marshal(s)
	if e != nil {
		return e
	}
	b, e := json.Marshal(envelope{payload, fmt.Sprintf("%x", sha256.Sum256(payload))})
	if e != nil {
		return e
	}
	b = append(b, '\n')
	if len(b) > limit {
		return fmt.Errorf("каталог превышает лимит")
	}
	tmp := filepath.Join(dir, temp)
	if e = os.Remove(tmp); e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	f, e := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer os.Remove(tmp)
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	if e = durable.ReplaceFile(tmp, filepath.Join(dir, name)); e != nil {
		return fmt.Errorf("%w: %v", ErrPublicationUnknown, e)
	}
	if e = durable.SyncDir(dir); e != nil {
		return fmt.Errorf("%w: %v", ErrPublicationUnknown, e)
	}
	return nil
}
