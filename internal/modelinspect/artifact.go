package modelinspect

import (
	"context"
	"fmt"
	"io"
)

// ObserveLocalArtifact reuses the pinned read-only file boundary for an explicit
// local executable observation. The caller supplies a bounded structural probe;
// neither this function nor the probe is a permission to execute the artifact.
func ObserveLocalArtifact(ctx context.Context, path string, maxBytes int64, probe func(io.ReaderAt, int64) error, progress func(InspectionProgress)) (Fingerprint, error) {
	if e := ctx.Err(); e != nil {
		return Fingerprint{}, e
	}
	if e := checkLocalFilePath(path); e != nil {
		return Fingerprint{}, e
	}
	f, id, e := openPinnedRead(path)
	if e != nil {
		return Fingerprint{}, e
	}
	defer f.Close()
	if id.Size <= 0 || id.Size > maxBytes || probe == nil {
		return Fingerprint{}, fmt.Errorf("недопустимый размер исполняемого компонента")
	}
	a, e := fingerprintPinned(ctx, f, id, "runtime_initial", progress)
	if e != nil {
		return Fingerprint{}, e
	}
	if e = ctx.Err(); e != nil {
		return Fingerprint{}, e
	}
	if e = probe(io.NewSectionReader(f, 0, id.Size), id.Size); e != nil {
		return Fingerprint{}, e
	}
	b, e := fingerprintPinned(ctx, f, id, "runtime_final", progress)
	if e != nil {
		return Fingerprint{}, e
	}
	if a != b {
		return Fingerprint{}, fmt.Errorf("исполняемый компонент изменился")
	}
	if e = checkRegistryIdentity(path, f, id); e != nil {
		return Fingerprint{}, e
	}
	return b, ctx.Err()
}
