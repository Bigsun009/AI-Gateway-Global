package modelinspect

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRegistryFingerprintAndCancellation(t *testing.T) {
	p := makeDecisionFixture(t, "clef", true, true)
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	want := fmt.Sprintf("%x", sha256.Sum256(b))
	r, fp, e := InspectFingerprint(context.Background(), p, "", nil)
	if e != nil || !r.Accepted() || fp.SHA256 != want || fp.Size != int64(len(b)) {
		t.Fatal(r.Valid, fp, e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, e = FingerprintModel(ctx, p, func(pr InspectionProgress) { cancel() })
	if e == nil {
		t.Fatal("cancelled hash accepted")
	}
	p, sha := createInspectionFixture(t, []byte("ok"), []byte("ok"))
	var initial int
	r, fp, e = InspectFingerprint(context.Background(), p, sha, func(pr InspectionProgress) {
		if pr.Phase == "registry_initial" {
			initial++
		}
	})
	if e != nil || r.TrustedProvenance != "verified" || fp.SHA256 != sha || initial != 0 {
		t.Fatal(fp, e, initial)
	}
}
func TestRegistryRejectsLinksAndPathSwap(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires native reparse fixture; Linux rename test")
	}
	p := makeDecisionFixture(t, "clef", true, true)
	link := filepath.Join(t.TempDir(), "link.gguf")
	if e := os.Symlink(p, link); e != nil {
		t.Fatal(e)
	}
	if _, e := FingerprintModel(context.Background(), link, nil); e == nil {
		t.Fatal("symlink accepted")
	}
	parent := filepath.Join(t.TempDir(), "parent")
	if e := os.Symlink(filepath.Dir(p), parent); e != nil {
		t.Fatal(e)
	}
	if _, e := FingerprintModel(context.Background(), filepath.Join(parent, filepath.Base(p)), nil); e == nil {
		t.Fatal("ancestor symlink accepted")
	}
	swapped := false
	_, e := FingerprintModel(context.Background(), p, func(pr InspectionProgress) {
		if !swapped {
			swapped = true
			b, e := os.ReadFile(p)
			if e != nil {
				t.Fatal(e)
			}
			if e = os.Rename(p, p+".old"); e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(p, b, 0600); e != nil {
				t.Fatal(e)
			}
		}
	})
	if e == nil {
		t.Fatal("path substitution accepted")
	}
}
