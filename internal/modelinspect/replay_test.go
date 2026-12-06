// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplayRejectsDeflate(t *testing.T) {
	d := t.TempDir()
	path := filepath.Join(d, "bad.omodel")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	manifest := "omodel.version=1\ncontainer=zip64-store\npackage.id=bad\nfamily=Bad\nruntime=onnxruntime\nprimary.variant=main\npayload.count=1\nhash=sha256\ncompression=store\nmanifest.encoding=utf-8\nmanifest.newline=lf\npayload.0.name=a.onnx\npayload.0.role=model\npayload.0.variant=main\npayload.0.path=payload/a.onnx\npayload.0.size=1\npayload.0.sha256=" + strings.Repeat("0", 64) + "\n"
	mh := &zip.FileHeader{Name: "manifest.omf", Method: zip.Store}
	mw, _ := zw.CreateHeader(mh)
	_, _ = io.WriteString(mw, manifest)
	ph := &zip.FileHeader{Name: "payload/a.onnx", Method: zip.Deflate}
	pw, _ := zw.CreateHeader(ph)
	_, _ = pw.Write([]byte{1})
	_ = zw.Close()
	_ = f.Close()
	r, err := NewApp().ReplayOModel(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Payloads) != 0 {
		t.Fatal("invalid compression must stop before payload reads")
	}
	if r.Verdict != ReplayModified {
		t.Fatalf("deflate must fail: %+v", r)
	}
}

func TestManifestRejectsUnknownKey(t *testing.T) {
	raw := "omodel.version=1\ncontainer=zip64-store\npackage.id=x\nfamily=X\nruntime=llama.cpp\nprimary.variant=main\npayload.count=1\nhash=sha256\ncompression=store\nmanifest.encoding=utf-8\nfoo.bar=baz\npayload.0.name=x.gguf\npayload.0.role=model\npayload.0.variant=main\npayload.0.path=payload/x.gguf\npayload.0.size=1\npayload.0.sha256=" + strings.Repeat("a", 64) + "\n"
	if _, err := parseFormat1Manifest([]byte(raw)); err == nil {
		t.Fatal("unknown key must fail")
	}
}

func TestPayloadPathStrictASCII(t *testing.T) {
	bad := []string{"payload/модель.gguf", "payload/a b.gguf", "payload/../a.gguf", "payload/CON.txt", "payload/com0.bin", "payload/a//b"}
	for _, p := range bad {
		if err := validatePayloadPath(p); err == nil {
			t.Fatalf("path must fail: %s", p)
		}
	}
}

func TestReplayOldUnalignedStorePackageWarnsButRemainsIntact(t *testing.T) {
	d := t.TempDir()
	path := filepath.Join(d, "old.omodel")
	payload := []byte("x")
	h := sha256.Sum256(payload)
	manifest := "omodel.version=1\ncontainer=zip64-store\npackage.id=old\nfamily=Old\nruntime=onnxruntime\nprimary.variant=main\npayload.count=1\nhash=sha256\ncompression=store\nmanifest.encoding=utf-8\nmanifest.newline=lf\npayload.0.name=model.onnx\npayload.0.role=model\npayload.0.variant=main\npayload.0.path=payload/model.onnx\npayload.0.size=1\npayload.0.sha256=" + hex.EncodeToString(h[:]) + "\n"
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	mh := &zip.FileHeader{Name: "manifest.omf", Method: zip.Store}
	mw, _ := zw.CreateHeader(mh)
	_, _ = io.WriteString(mw, manifest)
	ph := &zip.FileHeader{Name: "payload/model.onnx", Method: zip.Store}
	pw, _ := zw.CreateHeader(ph)
	_, _ = pw.Write(payload)
	_ = zw.Close()
	_ = f.Close()
	rep, err := NewApp().ReplayOModel(path)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Verdict != ReplayIntact {
		t.Fatalf("old unaligned STORE package should remain intact: %+v", rep.Findings)
	}
	warn := false
	for _, f := range rep.Findings {
		if f.Code == "PAYLOAD_UNALIGNED" && f.Severity == Warning {
			warn = true
		}
	}
	if !warn {
		t.Fatalf("expected PAYLOAD_UNALIGNED warning: %+v", rep.Findings)
	}
}
