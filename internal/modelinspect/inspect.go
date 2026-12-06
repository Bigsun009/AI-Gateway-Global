package modelinspect

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SourceVersion identifies the pinned deterministic recipe snapshot, not an
// installed runtime version or a runtime qualification certificate.
const SourceVersion = "OmniLoom OModel Builder 9.3.6 AI"

type InspectionKind string

const (
	InspectionFile      InspectionKind = "file"
	InspectionDirectory InspectionKind = "directory"
	InspectionPackage   InspectionKind = "omodel"
)

// Inspection contains one kind of result. Valid structure and package integrity
// are not proof that an installed inference runtime can load the model.
type Inspection struct {
	SourceVersion string
	Kind          InspectionKind
	Analysis      *Analysis
	Package       *OModelReplayReport
}

// InspectLocal runs a synchronous, read-only inspection on an explicitly selected
// trusted local path. Each call owns a fresh session. The caller must enforce
// resource admission; this function is deliberately NOT wired to HTTP/MCP or
// a concurrent scheduler until cancellation and aggregate parser limits exist.
// expectedSHA256 is optional and is meaningful only for an .omodel container.
func InspectLocal(path, expectedSHA256 string) (Inspection, error) {
	return InspectLocalContext(context.Background(), path, expectedSHA256)
}

// InspectLocalContext supports cancellation of package and GGUF reads; other
// standalone legacy formats and folder recipes are not fully cancellable.
func InspectLocalContext(ctx context.Context, path, expectedSHA256 string) (Inspection, error) {
	return inspectLocal(ctx, path, expectedSHA256, nil, false)
}

// InspectionProgress is phase-local; bytes count actual reads, not estimated weights.
type InspectionProgress struct {
	Phase        string
	Bytes, Total int64
}

// InspectModelFile restricts the production local route to qualified parser entry
// points; no directory traversal or other legacy format parsers are dispatched.
func InspectModelFile(ctx context.Context, path, expectedSHA256 string, progress func(InspectionProgress)) (Inspection, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".gguf" && ext != ".omodel" {
		return Inspection{}, fmt.Errorf("поддерживаются только файлы GGUF и .omodel")
	}
	st, e := os.Lstat(path)
	if e != nil {
		return Inspection{}, e
	}
	if !st.Mode().IsRegular() {
		return Inspection{}, fmt.Errorf("ожидался обычный файл модели")
	}
	return inspectLocal(ctx, path, expectedSHA256, progress, true)
}

func inspectLocal(ctx context.Context, path, expectedSHA256 string, progress func(InspectionProgress), fileOnly bool) (Inspection, error) {
	var result Inspection
	if e := ctx.Err(); e != nil {
		return result, e
	}
	if !filepath.IsAbs(path) {
		return result, fmt.Errorf("требуется абсолютный путь к локальной модели")
	}
	st, err := os.Lstat(path)
	if err != nil {
		return result, err
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return result, fmt.Errorf("символическая ссылка запрещена")
	}
	if err := rejectReparsePoint(path); err != nil {
		return result, err
	}
	if (fileOnly && !st.Mode().IsRegular()) || (!st.IsDir() && !st.Mode().IsRegular()) {
		return result, fmt.Errorf("ожидался обычный файл или каталог")
	}
	result.SourceVersion = SourceVersion
	app := NewApp()
	app.ctx = ctx
	app.onProgress = progress
	if st.Mode().IsRegular() && strings.EqualFold(filepath.Ext(path), ".omodel") {
		expected := strings.ToLower(strings.TrimSpace(expectedSHA256))
		if expected != "" && !sha256LowerRE.MatchString(expected) {
			return Inspection{}, fmt.Errorf("expected SHA-256 должен содержать 64 hex-символа")
		}
		result.Kind = InspectionPackage
		result.Package, err = app.ReplayOModelWithExpectedSHAContext(ctx, path, expected)
	} else {
		if strings.TrimSpace(expectedSHA256) != "" {
			return Inspection{}, fmt.Errorf("expected SHA-256 применяется только к контейнеру .omodel")
		}
		if st.IsDir() {
			result.Kind = InspectionDirectory
		} else {
			result.Kind = InspectionFile
		}
		if fileOnly {
			result.Analysis, err = app.analyzeSingle(path)
			if err == nil {
				finalizeAnalysis(result.Analysis)
			}
		} else {
			result.Analysis, err = app.AnalyzeDeterministic(path)
		}
	}
	if err != nil {
		return Inspection{}, err
	}
	if e := ctx.Err(); e != nil {
		return Inspection{}, e
	}
	return result, nil
}
