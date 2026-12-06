package modelinspect

import (
	"context"
	"fmt"
	"io"
)

// WithVerifiedLocalArtifact holds the existing read-only pinned file handle
// over an operator-authorized action. On Windows this denies file writes and
// deletion. It is not a sandbox or proof of the identity of adjacent DLLs or
// mutable parent directories. The action must report its own terminal state.
func WithVerifiedLocalArtifact(ctx context.Context, path string, expected Fingerprint, maxBytes int64, header func(io.ReaderAt, int64) error, action func() error, progress func(InspectionProgress)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if expected.Size <= 0 || expected.Size > maxBytes || header == nil || action == nil {
		return fmt.Errorf("invalid artifact verification request")
	}
	if err := checkLocalFilePath(path); err != nil {
		return err
	}
	f, id, err := openPinnedRead(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if id.Size != expected.Size {
		return fmt.Errorf("artifact size changed")
	}
	fp, err := fingerprintPinned(ctx, f, id, "runtime_initial", progress)
	if err != nil {
		return err
	}
	if fp != expected {
		return fmt.Errorf("artifact SHA-256 changed")
	}
	if err = header(io.NewSectionReader(f, 0, id.Size), id.Size); err != nil {
		return err
	}
	if err = checkRegistryIdentity(path, f, id); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = action(); err != nil {
		return err
	}
	fp, err = fingerprintPinned(ctx, f, id, "runtime_final", progress)
	if err != nil {
		return err
	}
	if fp != expected {
		return fmt.Errorf("artifact changed during action")
	}
	if err = checkRegistryIdentity(path, f, id); err != nil {
		return err
	}
	return ctx.Err()
}
