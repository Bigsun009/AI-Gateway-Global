package modelregistry

import (
	"aigateway/internal/modelinspect"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const MaxRuntimes = 32
const MaxRuntimeCatalogBytes = 1 << 20
const MaxRuntimeBinaryBytes = 512 << 20
const runtimeFile = "runtimes.v1.json"
const RuntimeRevision = "native-header-1"

type RuntimeEntry struct {
	ID             string                   `json:"id"`
	Path           string                   `json:"path"`
	Family         string                   `json:"declared_family"`
	Platform       string                   `json:"platform"`
	Fingerprint    modelinspect.Fingerprint `json:"fingerprint"`
	ExpectedSHA256 string                   `json:"expected_sha256,omitempty"`
	ProbeRevision  string                   `json:"probe_revision"`
	ObservedAt     time.Time                `json:"observed_at"`
	Qualification  string                   `json:"qualification"`
	VersionProbe   VersionEvidence          `json:"version_probe,omitzero"`
}
type RuntimeSnapshot struct {
	Version  int            `json:"version"`
	Runtimes []RuntimeEntry `json:"runtimes"`
}
type RuntimeRegistry struct {
	dir    string
	data   RuntimeSnapshot
	probes runtimeProbeSnapshot
	failed bool
}

func KnownRuntime(s string) bool {
	switch s {
	case "llama.cpp", "stable-diffusion.cpp", "audio.cpp", "moss-tts.cpp", "nemo-speech.cpp", "onnxruntime", "pytorch", "ctranslate2":
		return true
	}
	return false
}
func validRuntime(e RuntimeEntry) bool {
	return hexID(e.ID, 16) && KnownRuntime(e.Family) && modelinspect.ValidateLocalFilePath(e.Path) == nil && validPlatform(e.Platform) && hexID(e.Fingerprint.SHA256, 32) && e.Fingerprint.Size > 0 && e.Fingerprint.Size <= MaxRuntimeBinaryBytes && (e.ExpectedSHA256 == "" || e.ExpectedSHA256 == e.Fingerprint.SHA256) && e.ProbeRevision == RuntimeRevision && !e.ObservedAt.IsZero() && e.Qualification == "not_tested" && validVersionEvidence(e)
}
func validPlatform(p string) bool { return p == "windows/amd64" || p == "linux/amd64" }
func validateRuntimes(s RuntimeSnapshot) error {
	if s.Version != 1 || s.Runtimes == nil || len(s.Runtimes) > MaxRuntimes {
		return fmt.Errorf("недопустимый каталог рантаймов")
	}
	ids, paths := map[string]bool{}, map[string]bool{}
	for _, e := range s.Runtimes {
		if !validRuntime(e) || ids[e.ID] || paths[e.Path] {
			return fmt.Errorf("недопустимая запись рантайма")
		}
		ids[e.ID] = true
		paths[e.Path] = true
	}
	return nil
}
func OpenRuntimes(dir string) (*RuntimeRegistry, error) {
	r := &RuntimeRegistry{dir: dir, data: RuntimeSnapshot{1, []RuntimeEntry{}}}
	if e := readCatalog(dir, runtimeFile, MaxRuntimeCatalogBytes, &r.data); e != nil {
		return nil, e
	}
	if e := validateRuntimes(r.data); e != nil {
		return nil, e
	}
	if e := r.loadVersionProbes(); e != nil {
		return nil, e
	}
	return r, nil
}
func (r *RuntimeRegistry) Snapshot() RuntimeSnapshot {
	return RuntimeSnapshot{1, append([]RuntimeEntry{}, r.data.Runtimes...)}
}
func (r *RuntimeRegistry) Find(id string) (RuntimeEntry, bool) {
	for _, e := range r.data.Runtimes {
		if e.ID == id {
			return e, true
		}
	}
	return RuntimeEntry{}, false
}
func (r *RuntimeRegistry) ByPath(path string) (RuntimeEntry, bool) {
	for _, e := range r.data.Runtimes {
		if e.Path == path {
			return e, true
		}
	}
	return RuntimeEntry{}, false
}
func (r *RuntimeRegistry) Prepare(path, family, expected string) (string, error) {
	if r.failed || !KnownRuntime(family) {
		return "", fmt.Errorf("неподдерживаемая роль рантайма или каталог требует повторного открытия")
	}
	if e := modelinspect.ValidateLocalFilePath(path); e != nil {
		return "", e
	}
	if old, ok := r.ByPath(path); ok {
		if old.Family != family {
			return "", fmt.Errorf("нельзя изменить заявленную роль зарегистрированного пути")
		}
		if expected == "" {
			expected = old.ExpectedSHA256
		}
	} else if len(r.data.Runtimes) >= MaxRuntimes {
		return "", fmt.Errorf("каталог рантаймов заполнен")
	}
	if expected != "" && !hexID(expected, 32) {
		return "", fmt.Errorf("недопустимый SHA-256")
	}
	return expected, nil
}
func (r *RuntimeRegistry) Upsert(path, family, expected string, fp modelinspect.Fingerprint) (RuntimeEntry, error) {
	pin, e := r.Prepare(path, family, expected)
	if e != nil {
		return RuntimeEntry{}, e
	}
	if pin != "" && pin != fp.SHA256 {
		return RuntimeEntry{}, fmt.Errorf("SHA-256 рантайма не совпадает")
	}
	old, exists := r.ByPath(path)
	id := old.ID
	if !exists {
		var b [16]byte
		if _, e = rand.Read(b[:]); e != nil {
			return RuntimeEntry{}, e
		}
		id = hex.EncodeToString(b[:])
	}
	entry := RuntimeEntry{id, path, family, runtime.GOOS + "/" + runtime.GOARCH, fp, pin, RuntimeRevision, time.Now().UTC(), "not_tested", VersionEvidence{}}
	next := r.Snapshot()
	if exists {
		for i, v := range next.Runtimes {
			if v.ID == id {
				next.Runtimes[i] = entry
				break
			}
		}
	} else {
		next.Runtimes = append(next.Runtimes, entry)
	}
	if e = validateRuntimes(next); e != nil {
		return RuntimeEntry{}, e
	}
	if e = saveCatalog(r.dir, runtimeFile, "runtimes.v1.tmp", MaxRuntimeCatalogBytes, withoutVersionEvidence(next)); e != nil {
		r.failed = true
		return RuntimeEntry{}, e
	}
	r.data = next
	return entry, nil
}

// Native header check is only a bounded format/architecture hint, NOT a loader,
// dependency check, publisher signature, or proof of a functioning executable.
func nativeHeader(r io.ReaderAt, size int64, platform string) error {
	bad := fmt.Errorf("неподдерживаемый или повреждённый заголовок исполняемого компонента")
	var h [64]byte
	if size < 64 {
		return bad
	}
	if _, e := r.ReadAt(h[:], 0); e != nil {
		return e
	}
	le := binary.LittleEndian
	switch platform {
	case "windows/amd64":
		if string(h[:2]) != "MZ" {
			return bad
		}
		off := int64(le.Uint32(h[60:]))
		if off < 64 || off > size-26 {
			return bad
		}
		var p [26]byte
		if _, e := r.ReadAt(p[:], off); e != nil {
			return e
		}
		chars := le.Uint16(p[22:])
		opt := int64(le.Uint16(p[20:]))
		if string(p[:4]) != "PE\x00\x00" || le.Uint16(p[4:]) != 0x8664 || le.Uint16(p[6:]) == 0 || chars&2 == 0 || chars&0x2000 != 0 || opt < 112 || off+24+opt > size || le.Uint16(p[24:]) != 0x20b {
			return bad
		}
	case "linux/amd64":
		typ := le.Uint16(h[16:])
		if string(h[:4]) != "\x7fELF" || h[4] != 2 || h[5] != 1 || h[6] != 1 || (typ != 2 && typ != 3) || le.Uint16(h[18:]) != 62 || le.Uint32(h[20:]) != 1 || le.Uint64(h[24:]) == 0 || le.Uint16(h[52:]) != 64 {
			return bad
		}
		off := le.Uint64(h[32:])
		n := uint64(le.Uint16(h[56:]))
		if n == 0 || le.Uint16(h[54:]) != 56 || off > uint64(size) || n*56 > uint64(size)-off {
			return bad
		}
	default:
		return bad
	}
	return nil
}
func ObserveRuntime(ctx context.Context, path string, progress func(modelinspect.InspectionProgress)) (modelinspect.Fingerprint, error) {
	platform := runtime.GOOS + "/" + runtime.GOARCH
	if !validPlatform(platform) || runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(path), ".exe") {
		return modelinspect.Fingerprint{}, fmt.Errorf("требуется локальный исполняемый компонент amd64 (.exe на Windows)")
	}
	return modelinspect.ObserveLocalArtifact(ctx, path, MaxRuntimeBinaryBytes, func(r io.ReaderAt, n int64) error { return nativeHeader(r, n, platform) }, progress)
}
