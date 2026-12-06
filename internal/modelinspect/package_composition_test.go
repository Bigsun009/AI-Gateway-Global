package modelinspect

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackageCompositionReadsGGUFMetadata(t *testing.T) {
	d := t.TempDir()
	main := filepath.Join(d, "main.gguf")
	proj := filepath.Join(d, "projector.gguf")
	embed := filepath.Join(d, "embed.gguf")
	draft := filepath.Join(d, "head.gguf")
	fakeGGUFBackboneWithType(t, main, "Fixture MTP", "qwen3", "model", 2, []int{0, 1, 2}, 32)
	fakeGGUFWithMetadata(t, proj, "Projector", "clip", "mmproj", 0, map[string]string{"clip.has_vision_encoder": "true"})
	fakeGGUF(t, embed, "Fixture embedding", "bert", 32)
	fakeGGUFWithType(t, draft, "Fixture MTP head", "gemma4-assistant", "mtp", 32)
	items := []struct {
		path, role string
		data       []byte
	}{{main, "model", nil}, {proj, "mmproj", nil}, {embed, "model", nil}, {draft, "mtp", nil}}
	var b strings.Builder
	fmt.Fprint(&b, "omodel.version=1\ncontainer=zip64-store\npackage.id=fixture\nfamily=Fixture\nruntime=llama.cpp\nprimary.variant=main\npayload.count=4\nhash=sha256\ncompression=store\nmanifest.encoding=utf-8\nmanifest.newline=lf\n")
	for i := range items {
		p := &items[i]
		var e error
		p.data, e = os.ReadFile(p.path)
		if e != nil {
			t.Fatal(e)
		}
		name := filepath.Base(p.path)
		fmt.Fprintf(&b, "payload.%d.name=%s\npayload.%d.role=%s\npayload.%d.variant=main\npayload.%d.path=payload/%s\npayload.%d.size=%d\npayload.%d.sha256=%x\n", i, name, i, p.role, i, i, name, i, len(p.data), i, sha256.Sum256(p.data))
	}
	pkg := filepath.Join(d, "Комплект.omodel")
	f, e := os.Create(pkg)
	if e != nil {
		t.Fatal(e)
	}
	z := zip.NewWriter(f)
	write := func(name string, data []byte) {
		w, e := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write(data); e != nil {
			t.Fatal(e)
		}
	}
	write("manifest.omf", []byte(b.String()))
	for _, p := range items {
		write("payload/"+filepath.Base(p.path), p.data)
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	before, e := os.ReadFile(pkg)
	if e != nil {
		t.Fatal(e)
	}
	r, fp, e := InspectFingerprint(context.Background(), pkg, "", nil)
	if e != nil {
		t.Fatal(e, r.Findings)
	}
	v := r.Variants()
	if v.Mode != "single_set" || v.Count != 1 || v.MinPayloadBytes == 0 || v.MaxPayloadBytes != v.MinPayloadBytes {
		t.Fatal(v)
	}
	c := r.Composition()
	if !c.Vision || !c.Projector || !c.IntegratedMTP || !c.ExternalMTP || !c.Embedding || c.Components != 4 {
		t.Fatal(c, r.Payloads)
	}
	after, e := os.ReadFile(pkg)
	if e != nil || sha256.Sum256(before) != sha256.Sum256(after) || fp.SHA256 != fmt.Sprintf("%x", sha256.Sum256(before)) {
		t.Fatal("package modified", e)
	}
}
