package modelinspect

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestVerifiedLocalArtifact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.exe")
	content := []byte("test binary")
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	expected := Fingerprint{SHA256: fmt.Sprintf("%x", sha256.Sum256(content)), Size: int64(len(content))}
	header := func(r io.ReaderAt, n int64) error { return nil }
	called := 0
	action := func() error { called++; return nil }
	if err := WithVerifiedLocalArtifact(context.Background(), path, expected, 100, header, action, nil); err != nil || called != 1 {
		t.Fatal(err, called)
	}
	bad := expected
	bad.SHA256 = fmt.Sprintf("%064d", 0)
	if err := WithVerifiedLocalArtifact(context.Background(), path, bad, 100, header, action, nil); err == nil || called != 1 {
		t.Fatal("wrong digest dispatched", err, called)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := WithVerifiedLocalArtifact(ctx, path, expected, 100, header, action, nil); err == nil || called != 1 {
		t.Fatal("cancel dispatched", err, called)
	}
}
