package service

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/core"
	"archive/zip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestOfflineModelInspectionAdmission(t *testing.T) {
	d := t.TempDir()
	cfg := filepath.Join(d, "gateway.cfg")
	if e := os.WriteFile(cfg, []byte(`{}`), 0600); e != nil {
		t.Fatal(e)
	}
	state := filepath.Join(d, "gateway-state")
	if e := os.Mkdir(state, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(state, "admission.state"), []byte("AI-Gateway checkpoint v1\nidle\n"), 0600); e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(d, "Модель.omodel")
	f, e := os.Create(p)
	if e != nil {
		t.Fatal(e)
	}
	z := zip.NewWriter(f)
	payload := []byte("fixture")
	m := fmt.Sprintf("omodel.version=1\ncontainer=zip64-store\npackage.id=fixture\nfamily=Fixture\nruntime=onnxruntime\nprimary.variant=main\npayload.count=1\nhash=sha256\ncompression=store\nmanifest.encoding=utf-8\nmanifest.newline=lf\npayload.0.name=model.onnx\npayload.0.role=model\npayload.0.variant=main\npayload.0.path=payload/model.onnx\npayload.0.size=%d\npayload.0.sha256=%x\n", len(payload), sha256.Sum256(payload))
	for _, x := range []struct {
		name string
		data []byte
	}{{"manifest.omf", []byte(m)}, {"payload/model.onnx", payload}} {
		w, e := z.CreateHeader(&zip.FileHeader{Name: x.name, Method: zip.Store})
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write(x.data); e != nil {
			t.Fatal(e)
		}
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	s, dirty, e := checkpoint.Open(state)
	if e != nil || dirty {
		t.Fatal(e, dirty)
	}
	if _, e = InspectModel(context.Background(), cfg, p, "", nil); e == nil {
		t.Fatal("owner lock bypass")
	}
	s.Close()
	r, e := InspectModel(context.Background(), cfg, p, "", nil)
	if e != nil || r.Package == nil || r.Package.PackageIntegrity != "intact" {
		t.Fatalf("%+v %v", r, e)
	}
	s, dirty, e = checkpoint.Open(state)
	if e != nil || dirty {
		t.Fatal(e, dirty)
	}
	snap := s.Snapshot()
	last := snap.Records[len(snap.Records)-1]
	if last.Route != "model_inspect" || last.Binding != "local_operator" || last.Phase != "settled" {
		t.Fatal(last)
	}
	c := core.NewOfflineModelCore(s, false, 0)
	if e = c.RunToolTask(context.Background(), func(context.Context) bool { t.Fatal("wrong route"); return true }); !errors.Is(e, core.ErrModel) {
		t.Fatal(e)
	}
	if e = c.RunModelInspection(context.Background(), func(context.Context) bool { return false }); !errors.Is(e, core.ErrUncertain) {
		t.Fatal(e)
	}
	s.Close()
	if _, e = InspectModel(context.Background(), cfg, p, "", nil); !errors.Is(e, core.ErrUncertain) {
		t.Fatalf("quarantine bypass %v", e)
	}
}
