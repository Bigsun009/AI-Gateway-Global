package modelinspect

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverDirectoryBoundedReadOnly(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "Русские модели")
	if e := os.Mkdir(sub, 0700); e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{"a.GGUF", "b.omodel", "c.onnx", "ignore.txt"} {
		if e := os.WriteFile(filepath.Join(sub, p), []byte("not a model"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	if e := os.Symlink(sub, filepath.Join(root, "link")); e != nil {
		t.Log(e)
	}
	r, e := DiscoverDirectory(context.Background(), root)
	if e != nil || len(r.Candidates) != 3 {
		t.Fatal(r, e)
	}
	for _, c := range r.Candidates {
		if c.Size != 11 {
			t.Fatal(c)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = DiscoverDirectory(ctx, root); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	for i := 0; i < MaxDirectoryModels; i++ {
		if e = os.WriteFile(filepath.Join(root, fmt.Sprintf("%d.gguf", i)), nil, 0600); e != nil {
			t.Fatal(e)
		}
	}
	r, e = DiscoverDirectory(context.Background(), root)
	if e != nil || len(r.Candidates) != MaxDirectoryModels || !r.Truncated {
		t.Fatal(r, e)
	}
}
func TestCompositionDistinguishesPackageRoles(t *testing.T) {
	r := LocalReport{Kind: InspectionPackage, Payloads: []ReplayPayload{{Role: "model", IntegratedMTP: true}, {Role: "mmproj", AudioEvidence: true}, {Role: "mtp", SpeculativeType: "draft-mtp"}, {Role: "model", IdentifiedRole: RoleEmbeddingModel}, {Role: "model", IdentifiedRole: RoleReranker}}}
	c := r.Composition()
	if c.Vision || !c.Audio || !c.Projector || !c.IntegratedMTP || !c.ExternalMTP || !c.Draft || !c.Embedding || !c.Reranker || c.Components != 5 {
		t.Fatal(c)
	}
	r.Payloads[1].VisionEvidence = true
	if !r.Composition().Vision {
		t.Fatal("vision missing")
	}
}
