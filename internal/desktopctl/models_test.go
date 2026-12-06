package desktopctl

import (
	"aigateway/internal/modelregistry"
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalModelGUIFlowBeforeProviderSetup(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, "gateway.cfg")
	o := NewOwner(cfg)
	c, _ := peer(t, o)
	ctx := context.Background()
	if _, e := c.ModelDirectory(ctx, root); e == nil {
		t.Fatal("first-run confirmation bypass")
	}
	if e := c.ConfirmOfflineModelIdle(); e != nil {
		t.Fatal(e)
	}
	var b bytes.Buffer
	b.WriteString("GGUF")
	binary.Write(&b, binary.LittleEndian, uint32(3))
	binary.Write(&b, binary.LittleEndian, uint64(0))
	binary.Write(&b, binary.LittleEndian, uint64(3))
	for _, m := range [][2]string{{"general.name", "Fixture"}, {"general.architecture", "llama"}, {"general.type", "model"}} {
		binary.Write(&b, binary.LittleEndian, uint64(len(m[0])))
		b.WriteString(m[0])
		binary.Write(&b, binary.LittleEndian, uint32(8))
		binary.Write(&b, binary.LittleEndian, uint64(len(m[1])))
		b.WriteString(m[1])
	}
	p := filepath.Join(root, "Модель.gguf")
	if e := os.WriteFile(p, b.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	d, e := c.ModelDirectory(ctx, root)
	if e != nil || len(d.Candidates) != 1 {
		t.Fatal(d, e)
	}
	entry, e := c.RegisterLocalModel(ctx, p, func(int, int, string) {})
	if e != nil || entry.Summary.Composition.Components != 1 {
		t.Fatal(entry, e)
	}
	l, e := c.LocalModels()
	if e != nil || len(l.Catalog.Models) != 1 || l.RecoveryRequired {
		t.Fatal(l, e)
	}
	plan, e := c.LocalModelPlan([]string{entry.ID}, 4096)
	if e != nil || plan.StoredBytes != uint64(b.Len()) || plan.Qualification != "not_tested" || plan.Budget == nil || plan.Residency == nil || plan.Residency.State != "profiles_missing" {
		t.Fatal(plan, e)
	}
	// The fixture is a test binary, not a qualified runtime. Registration never executes it.
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(exe)
	if e != nil {
		t.Fatal(e)
	}
	rp := filepath.Join(root, "runtime.exe")
	if e = os.WriteFile(rp, raw, 0600); e != nil {
		t.Fatal(e)
	}
	rt, e := c.RegisterLocalRuntime(ctx, rp, "llama.cpp", func(int, int, string) {})
	if e != nil || rt.Qualification != "not_tested" {
		t.Fatal(rt, e)
	}
	rs, e := c.LocalRuntimes()
	if e != nil || len(rs.Catalog.Runtimes) != 1 {
		t.Fatal(rs, e)
	}
	m, e := c.MatchLocalRuntime(ctx, entry.ID, rt.ID, func(int, int, string) {})
	if e != nil || m.Status != "candidate_match_unqualified" || m.LaunchAllowed {
		t.Fatal(m, e)
	}
	if _, e = os.Stat(cfg); !os.IsNotExist(e) {
		t.Fatal("unexpected config", e)
	}
}
func TestBuilderRuntimeFamilies(t *testing.T) {
	for _, family := range []string{"llama.cpp", "stable-diffusion.cpp", "onnxruntime", "pytorch", "audio.cpp", "moss-tts.cpp", "nemo-speech.cpp"} {
		if !modelregistry.KnownRuntime(family) {
			t.Fatal(family)
		}
	}
}
