package modelinspect

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Fingerprint binds a read-only observation to the entire file, not just its
// header or timestamp. It is not a trusted signature or runtime certificate.
type Fingerprint struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// ValidateRegistryPath accepts explicitly selected absolute local model paths.
// Network/device namespaces and alternate data streams are excluded on Windows.
func ValidateLocalFilePath(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || len(path) > 16384 || !utf8.ValidString(path) || strings.ContainsFunc(path, unicode.IsControl) {
		return fmt.Errorf("требуется нормализованный абсолютный путь к локальному файлу")
	}
	if runtime.GOOS == "windows" {
		v := filepath.VolumeName(path)
		if len(v) != 2 || v[1] != ':' || strings.Contains(path[2:], ":") {
			return fmt.Errorf("сетевой или специальный путь запрещён")
		}
	}
	return nil
}

func ValidateRegistryPath(path string) error {
	if e := ValidateLocalFilePath(path); e != nil {
		return e
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".gguf" && ext != ".omodel" {
		return fmt.Errorf("поддерживаются GGUF и .omodel")
	}
	return nil
}

// Check every path component. The checks are repeated after reading; the
// Windows pinned handle denies writers and deletion of the file itself.
// This is not a sandbox against an adversary concurrently rewriting parents.
func checkRegistryPath(path string) error {
	if e := ValidateRegistryPath(path); e != nil {
		return e
	}
	return checkLocalFilePath(path)
}
func checkLocalFilePath(path string) error {
	if e := ValidateLocalFilePath(path); e != nil {
		return e
	}
	for p := path; ; p = filepath.Dir(p) {
		s, e := os.Lstat(p)
		if e != nil {
			return e
		}
		if s.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("ссылка запрещена: %s", p)
		}
		if e = rejectReparsePoint(p); e != nil {
			return e
		}
		if p == path && !s.Mode().IsRegular() || p != path && !s.IsDir() {
			return fmt.Errorf("недопустимый объект: %s", p)
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return nil
}
func checkRegistryIdentity(path string, f *os.File, initial openedIdentity) error {
	if e := checkLocalFilePath(path); e != nil {
		return e
	}
	post, e := f.Stat()
	if e != nil {
		return e
	}
	current, e := os.Lstat(path)
	if e != nil {
		return e
	}
	if !sameOpenedObject(initial.Info, post) || !sameOpenedObject(initial.Info, current) {
		return fmt.Errorf("файл модели изменился во время проверки")
	}
	return nil
}
func fingerprintPinned(ctx context.Context, f *os.File, id openedIdentity, phase string, progress func(InspectionProgress)) (Fingerprint, error) {
	if e := ctx.Err(); e != nil {
		return Fingerprint{}, e
	}
	if id.Size <= 0 {
		return Fingerprint{}, fmt.Errorf("пустой файл модели")
	}
	var n int64
	r := &replayReader{ctx: ctx, src: f, report: func(k int64) {
		n += k
		if progress != nil {
			progress(InspectionProgress{phase, n, id.Size})
		}
	}}
	hash, e := hashReaderAt(r, id.Size)
	if e != nil {
		return Fingerprint{}, e
	}
	if e = r.check(); e != nil {
		return Fingerprint{}, e
	}
	return Fingerprint{hash, id.Size}, nil
}

// FingerprintModel revalidates the full content before a historical report may
// be reused. No timestamp-only cache hits; cancellation is checked between reads.
func FingerprintModel(ctx context.Context, path string, progress func(InspectionProgress)) (Fingerprint, error) {
	if e := ctx.Err(); e != nil {
		return Fingerprint{}, e
	}
	if e := checkRegistryPath(path); e != nil {
		return Fingerprint{}, e
	}
	f, id, e := openPinnedRead(path)
	if e != nil {
		return Fingerprint{}, e
	}
	defer f.Close()
	fp, e := fingerprintPinned(ctx, f, id, "registry_verify", progress)
	if e != nil {
		return Fingerprint{}, e
	}
	if e = checkRegistryIdentity(path, f, id); e != nil {
		return Fingerprint{}, e
	}
	return fp, ctx.Err()
}

// InspectFingerprint checks the same pinned object before and after the
// structural inspection. Linux readers cannot prevent hostile concurrent ABA
// writes; qualification/loading must establish their own immutable input.
func InspectFingerprint(ctx context.Context, path, expected string, progress func(InspectionProgress)) (LocalReport, Fingerprint, error) {
	if e := ctx.Err(); e != nil {
		return LocalReport{}, Fingerprint{}, e
	}
	if e := checkRegistryPath(path); e != nil {
		return LocalReport{}, Fingerprint{}, e
	}
	f, id, e := openPinnedRead(path)
	if e != nil {
		return LocalReport{}, Fingerprint{}, e
	}
	defer f.Close()
	// .omodel replay already hashes the entire container before and after
	// parsing; do not add a redundant initial pass. GGUF only parses metadata.
	var before Fingerprint
	if strings.EqualFold(filepath.Ext(path), ".gguf") {
		before, e = fingerprintPinned(ctx, f, id, "registry_initial", progress)
		if e != nil {
			return LocalReport{}, Fingerprint{}, e
		}
	}
	var i Inspection
	if strings.EqualFold(filepath.Ext(path), ".gguf") {
		if expected != "" {
			return LocalReport{}, Fingerprint{}, fmt.Errorf("expected SHA-256 применяется только к .omodel")
		}
		a := NewApp()
		a.ctx = ctx
		a.onProgress = progress
		analysis, err := a.analyzeSinglePinned(path, f)
		if err != nil {
			return LocalReport{}, Fingerprint{}, err
		}
		finalizeAnalysis(analysis)
		i = Inspection{SourceVersion: SourceVersion, Kind: InspectionFile, Analysis: analysis}
	} else {
		i, e = InspectModelFile(ctx, path, expected, progress)
		if e != nil {
			return LocalReport{}, Fingerprint{}, e
		}
	}
	r := i.Report()
	if !r.Accepted() {
		return r, Fingerprint{}, fmt.Errorf("модель не прошла структурную проверку или проверку доверенного SHA-256")
	}
	after, e := fingerprintPinned(ctx, f, id, "registry_final", progress)
	if e != nil {
		return LocalReport{}, Fingerprint{}, e
	}
	if (r.Kind == InspectionPackage && r.ContainerSHA256 != after.SHA256) || (r.Kind != InspectionPackage && before != after) {
		return LocalReport{}, Fingerprint{}, fmt.Errorf("содержимое модели изменилось")
	}
	if e = checkRegistryIdentity(path, f, id); e != nil {
		return LocalReport{}, Fingerprint{}, e
	}
	if e = ctx.Err(); e != nil {
		return LocalReport{}, Fingerprint{}, e
	}
	return r, after, nil
}
