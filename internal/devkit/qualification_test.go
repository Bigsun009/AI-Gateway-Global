package devkit

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func checkFixture(t *testing.T) (root, entry string) {
	t.Helper()
	root = t.TempDir()
	p := filepath.Join(root, "SDK", "Go", "1.0")
	entry = filepath.Join(p, "go", "bin", "go.exe")
	if err := os.MkdirAll(filepath.Dir(entry), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	metadata := func(name string, value any) {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		write(name, data)
	}
	pe := make([]byte, 96)
	copy(pe, "MZ")
	binary.LittleEndian.PutUint32(pe[60:64], 64)
	copy(pe[64:], "PE\x00\x00")
	binary.LittleEndian.PutUint16(pe[68:70], 0x8664)
	binary.LittleEndian.PutUint16(pe[84:86], 2)
	binary.LittleEndian.PutUint16(pe[86:88], 0x0002)
	binary.LittleEndian.PutUint16(pe[88:90], 0x20b)
	write(entry, pe)
	write(filepath.Join(filepath.Dir(p), "active.txt"), []byte("1.0\n"))
	list := []byte(fmt.Sprintf("%x  go/bin/go.exe\n", sha256.Sum256(pe)))
	write(filepath.Join(p, "files.sha256"), list)
	metadata(filepath.Join(p, "manifest.json"), Manifest{
		Schema: 1, ID: "go", Version: "1.0", Kind: "sdk", Platform: "windows-amd64",
		Entry: "go/bin/go.exe", Files: 1, SHA256: fmt.Sprintf("%x", sha256.Sum256(list)),
	})
	metadata(filepath.Join(root, "DevKit.json"), map[string]any{
		"schema": 1, "plugin_id": "ai-devkit", "devkit_version": Version, "platform": "windows-amd64",
		"active_package_count": 1,
		"packages": []map[string]string{
			{"id": "go", "version": "1.0"},
			{"id": "git", "version": "2.0", "status": "incoming_not_activated"},
		},
	})
	return root, entry
}

func TestDevKitCheckReportsIntegrityAndSuitability(t *testing.T) {
	root, entry := checkFixture(t)
	r, err := checkLocation(t.Context(), root, nil, nil)
	if err != nil || !r.Passed || len(r.Components) != 1 || r.Components[0].Files != 1 || !r.Components[0].Active {
		t.Fatalf("check: %+v, %v", r, err)
	}
	if len(r.Workflows) != 2 || r.Workflows[0].Status != "available" || r.Workflows[1].Status != "unavailable" {
		t.Fatalf("workflows: %+v", r.Workflows)
	}
	if err = os.WriteFile(entry, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err = checkLocation(t.Context(), root, nil, nil)
	if err != nil || r.Passed || len(r.Components) != 1 || !strings.Contains(r.Components[0].Issue, "digest mismatch") {
		t.Fatalf("tamper: %+v, %v", r, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := checkLocation(ctx, root, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func TestDevKitCheckIgnoresLegacyLauncher(t *testing.T) {
	root, _ := checkFixture(t)
	p := filepath.Join(root, "AI DevKit.exe")
	if err := os.WriteFile(p, []byte("legacy launcher"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := checkLocation(t.Context(), root, nil, nil)
	if err != nil || !r.Passed {
		t.Fatalf("unexpected result: %+v, %v", r, err)
	}
	for _, c := range r.Criteria {
		if c.ID == "execution_host" && c.Status == "warning" {
			return
		}
	}
	t.Fatalf("expected legacy launcher warning: %+v", r.Criteria)
}
