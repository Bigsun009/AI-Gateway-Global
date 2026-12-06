package modelinspect

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func createInspectionFixture(t *testing.T, actual, expected []byte) (string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Проверка модели.omodel")
	h := sha256.Sum256(expected)
	manifest := fmt.Sprintf("omodel.version=1\ncontainer=zip64-store\npackage.id=fixture\nfamily=Fixture\nruntime=onnxruntime\nprimary.variant=main\npayload.count=1\nhash=sha256\ncompression=store\nmanifest.encoding=utf-8\nmanifest.newline=lf\npayload.0.name=model.onnx\npayload.0.role=model\npayload.0.variant=main\npayload.0.path=payload/model.onnx\npayload.0.size=%d\npayload.0.sha256=%x\n", len(actual), h)
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	z := zip.NewWriter(f)
	for _, item := range []struct {
		name string
		data []byte
	}{{"manifest.omf", []byte(manifest)}, {"payload/model.onnx", actual}} {
		w, e := z.CreateHeader(&zip.FileHeader{Name: item.name, Method: zip.Store})
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write(item.data); e != nil {
			t.Fatal(e)
		}
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	sum := sha256.Sum256(b)
	return path, hex.EncodeToString(sum[:])
}
func TestInspectLocalPackageTrustAndIntegrityIndependent(t *testing.T) {
	path, sha := createInspectionFixture(t, []byte("a"), []byte("a"))
	for _, v := range []struct{ expected, trust string }{{"", "not_established"}, {sha, "verified"}, {strings.Repeat("0", 64), "failed"}} {
		r, e := InspectLocal(path, v.expected)
		if e != nil {
			t.Fatal(e)
		}
		if r.Kind != InspectionPackage || r.Analysis != nil || r.Package == nil || r.Package.PackageIntegrity != "intact" || r.Package.RuntimeQualification != "not_tested" || r.Package.TrustedProvenance != v.trust {
			t.Fatalf("unexpected result: %+v / %+v", r, r.Package)
		}
	}
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	h := sha256.Sum256(b)
	if hex.EncodeToString(h[:]) != sha {
		t.Fatal("inspection modified source")
	}
	path, sha = createInspectionFixture(t, []byte("b"), []byte("a"))
	r, e := InspectLocal(path, sha)
	if e != nil {
		t.Fatal(e)
	}
	if r.Package.PackageIntegrity != "modified" || r.Package.TrustedProvenance != "verified" || r.Package.Verdict != ReplayModified {
		t.Fatalf("integrity conflated with provenance: %+v", r.Package)
	}
}
func TestInspectLocalDecisionAndConcurrentSessions(t *testing.T) {
	path := makeDecisionFixture(t, "clef", true, true)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, e := InspectLocal(path, "")
			if e != nil {
				t.Error(e)
				return
			}
			if r.Kind != InspectionFile || r.Analysis == nil || !r.Analysis.Valid || r.Analysis.Kind != "decision" || r.Analysis.RuntimeQualification != "not_tested" || r.Package != nil {
				t.Errorf("unexpected result: %+v", r)
			}
		}()
	}
	wg.Wait()
}
func TestInspectLocalRejectsInvalidInput(t *testing.T) {
	path, _ := createInspectionFixture(t, []byte("a"), []byte("a"))
	if _, e := InspectLocal(path, "bad"); e == nil {
		t.Fatal("invalid expected SHA accepted")
	}
	if _, e := InspectLocal("relative.gguf", ""); e == nil {
		t.Fatal("relative path accepted")
	}
	if _, e := InspectLocal(t.TempDir(), strings.Repeat("a", 64)); e == nil {
		t.Fatal("expected package SHA accepted for directory")
	}
}
func TestProgressDoesNotInventMissingBytes(t *testing.T) {
	a := NewApp()
	p := NewProgress(a, 100)
	p.Add(30, "read")
	p.Complete("finished loop")
	p.Add(10, "late")
	if a.Health.ProgressDone != 30 || a.Health.ProgressTotal != 100 {
		t.Fatal(a.Health)
	}
}
