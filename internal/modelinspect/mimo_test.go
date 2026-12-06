// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeMiMoTemplate(t *testing.T, path string) {
	t.Helper()
	body := `{% if enable_thinking %}<think>{{ messages }}</think>{% endif %}{% if tools %}<tools>{{ tools }}</tools>{% endif %}{{ tool_calls }}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMiMoV26SelectsF16ProjectorOverQ8Alternative(t *testing.T) {
	root := t.TempDir()
	fakeGGUFWithType(t, filepath.Join(root, "MiMo-V2.6-Distill-Qwen-9B-Q4_K_M.gguf"), mimoV26CanonicalFamily, "qwen35", "model", 64)
	fakeGGUFWithType(t, filepath.Join(root, "MiMo-V2.6-Distill-Qwen-9B-mmproj-F16.gguf"), mimoV26CanonicalFamily+" projector F16", "clip", "mmproj", 0)
	fakeGGUFWithType(t, filepath.Join(root, "MiMo-V2.6-Distill-Qwen-9B-mmproj-Q8_0.gguf"), mimoV26CanonicalFamily+" projector Q8", "clip", "mmproj", 0)
	writeMiMoTemplate(t, filepath.Join(root, "mimo-v2.6-distill-chat-template.jinja"))

	an, err := (&App{}).AnalyzeDeterministic(root)
	if err != nil {
		t.Fatal(err)
	}
	if !an.Valid {
		t.Fatalf("MiMo alternatives invalid: %+v", an.Findings)
	}
	selected := ""
	excluded := 0
	for _, c := range an.Components {
		if c.Role != RoleVisionProjector {
			continue
		}
		if c.Selected {
			selected = c.Name
		} else {
			excluded++
		}
	}
	if !strings.Contains(strings.ToLower(selected), "f16") || excluded != 1 {
		t.Fatalf("F16 projector must win MAX selection; selected=%q excluded=%d components=%+v", selected, excluded, an.Components)
	}
}
