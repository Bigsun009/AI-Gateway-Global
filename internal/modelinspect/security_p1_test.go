// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnalyzeSingleRejectsSymlink(t *testing.T) {
	if os.Getenv("GOOS") == "windows" {
		t.Skip("covered by Windows native reparse tests")
	}
	d := t.TempDir()
	target := filepath.Join(d, "model.onnx")
	if err := os.WriteFile(target, []byte("model"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(d, "link.onnx")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := NewApp().AnalyzeDeterministic(link); err == nil || !strings.Contains(strings.ToLower(err.Error()), "ссыл") {
		t.Fatalf("single symlink must fail closed: %v", err)
	}
}

func TestAnalyzeFolderRejectsNestedSymlink(t *testing.T) {
	d := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.onnx")
	if err := os.WriteFile(outside, []byte("model"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(d, "linked.onnx")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := NewApp().AnalyzeDeterministic(d); err == nil || !strings.Contains(strings.ToLower(err.Error()), "ссыл") {
		t.Fatalf("folder analysis must fail closed on nested symlink: %v", err)
	}
}
