// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeSeedVR23BKit(t *testing.T, root string) {
	t.Helper()
	for _, name := range []string{"seedvr2_ema_3b.pth", "ema_vae.pth", "pos_emb.pt", "neg_emb.pt"} {
		fakeTorch(t, filepath.Join(root, name))
	}
}

func TestSeedVR23BOfficialKitRecognized(t *testing.T) {
	root := t.TempDir()
	fakeSeedVR23BKit(t, root)

	if err := os.WriteFile(filepath.Join(root, "apex-0.1-cp310-cp310-linux_x86_64.whl"), []byte("wheel"), 0o644); err != nil {
		t.Fatal(err)
	}

	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid || an.Runtime != "pytorch" || an.Family != seedVR2Family3B || an.PipelineRecipe != "seedvr2-3b-official" || an.Kind != "video-restoration-pipeline" {
		t.Fatalf("wrong SeedVR2-3B identity: %+v findings=%+v", an, an.Findings)
	}
	got := map[string]int{}
	for _, c := range an.Components {
		if c.Selected {
			got[c.Role]++
		}
	}
	if got[RoleMainModel] != 1 || got[RoleVAE] != 1 || got[RoleConditioningPositive] != 1 || got[RoleConditioningNegative] != 1 {
		t.Fatalf("wrong SeedVR2 roles: %+v", got)
	}
}

func TestSeedVR2VariantsAreNotSilentlyMixed(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"seedvr2_ema_7b.pth", "seedvr2_ema_7b_sharp.pth", "ema_vae.pth", "pos_emb.pt", "neg_emb.pt"} {
		fakeTorch(t, filepath.Join(root, name))
	}
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid || !an.NeedsResolution {
		t.Fatalf("7B and 7B-Sharp must remain mutually exclusive: %+v", an)
	}
}

func TestSeedVRForeignPayloadRejected(t *testing.T) {
	root := t.TempDir()
	fakeSeedVR23BKit(t, root)
	fakeTorch(t, filepath.Join(root, "foreign_model.pt"))
	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if an.Valid {
		t.Fatalf("foreign selected payload must invalidate SeedVR monolith")
	}
	found := false
	for _, f := range an.Findings {
		if f.Code == "SEEDVR_FOREIGN_COMPONENT" && strings.Contains(f.Message, "foreign_model.pt") {
			found = true
		}
	}
	if !found {
		t.Fatalf("foreign payload diagnostic missing: %+v", an.Findings)
	}
}
