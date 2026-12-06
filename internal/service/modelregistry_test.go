package service

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/modelinspect"
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func registryFixture(t *testing.T) (string, string, string) {
	t.Helper()
	d := t.TempDir()
	cfg := filepath.Join(d, "gateway.cfg")
	state := filepath.Join(d, "gateway-state")
	if e := os.WriteFile(cfg, []byte(`{}`), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Mkdir(state, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(state, "admission.state"), []byte("AI-Gateway checkpoint v1\nidle\n"), 0600); e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(d, "Модель.gguf")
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
	if e := os.WriteFile(p, b.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	return cfg, state, p
}
func TestRegistryLifecycleAndSameStatChange(t *testing.T) {
	cfg, state, p := registryFixture(t)
	ctx := context.Background()
	a, e := RegisterModel(ctx, cfg, p, "", nil)
	if e != nil {
		t.Fatal(e)
	}
	l, e := ListModels(cfg)
	if e != nil || len(l.Catalog.Models) != 1 || l.Status != "historical_not_revalidated" || l.RecoveryRequired {
		t.Fatal(l, e)
	}
	v, e := VerifyModel(ctx, cfg, a.ID, nil)
	if e != nil || v.Status != "content_match" || v.Cached == nil {
		t.Fatal(v, e)
	}
	st, _ := os.Stat(p)
	raw, _ := os.ReadFile(p)
	raw = bytes.Replace(raw, []byte("Fixture"), []byte("Changed"), 1)
	if e = os.WriteFile(p, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Chtimes(p, st.ModTime(), st.ModTime()); e != nil {
		t.Fatal(e)
	}
	v, e = VerifyModel(ctx, cfg, a.ID, nil)
	if e != nil || v.Status != "content_changed" || v.Cached != nil {
		t.Fatal(v, e)
	}
	b, e := RegisterModel(ctx, cfg, p, "", nil)
	if e != nil || a.ID != b.ID || a.Fingerprint == b.Fingerprint {
		t.Fatal(b, e)
	}
	s, dirty, e := checkpoint.Open(state)
	if e != nil || dirty {
		t.Fatal(e, dirty)
	}
	if _, e = ListModels(cfg); e == nil {
		t.Fatal("lock bypass")
	}
	s.Close()
	if _, e = VerifyModel(ctx, cfg, "unknown", nil); e == nil {
		t.Fatal("unknown ID accepted")
	}
}
func TestRegistryCancelPreservesCatalog(t *testing.T) {
	cfg, state, p := registryFixture(t)
	a, e := RegisterModel(context.Background(), cfg, p, "", nil)
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(state, "models.v1.json")
	before, _ := os.ReadFile(file)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, e = RegisterModel(ctx, cfg, p, "", func(pr modelinspect.InspectionProgress) { cancel() })
	if e == nil {
		t.Fatal("cancel accepted")
	}
	after, _ := os.ReadFile(file)
	if !bytes.Equal(before, after) {
		t.Fatal("cancel replaced catalog")
	}
	v, e := VerifyModel(context.Background(), cfg, a.ID, nil)
	if e != nil || v.Status != "content_match" {
		t.Fatal(v, e)
	}
	s, dirty, e := checkpoint.Open(state)
	if e != nil || dirty {
		t.Fatal(e, dirty)
	}
	s.Close()
}

func TestRegistryRecovery(t *testing.T) {
	cfg, state, p := registryFixture(t)
	ctx := context.Background()
	a, e := RegisterModel(ctx, cfg, p, "", nil)
	if e != nil {
		t.Fatal(e)
	}
	s, dirty, e := checkpoint.Open(state)
	if e != nil || dirty {
		t.Fatal(e, dirty)
	}
	if e = s.Save(true); e != nil {
		t.Fatal(e)
	}
	s.Close()
	l, e := ListModels(cfg)
	if e != nil || !l.RecoveryRequired || len(l.Catalog.Models) != 1 {
		t.Fatal(l, e)
	}
	if _, e = VerifyModel(ctx, cfg, a.ID, nil); e == nil {
		t.Fatal("verify bypassed quarantine")
	}
	if _, e = RegisterModel(ctx, cfg, p, "", nil); e == nil {
		t.Fatal("register bypassed quarantine")
	}
}

func TestRegistryPublicationFailureQuarantines(t *testing.T) {
	cfg, state, p := registryFixture(t)
	made := false
	_, e := RegisterModel(context.Background(), cfg, p, "", func(pr modelinspect.InspectionProgress) {
		if !made {
			made = true
			if err := os.Mkdir(filepath.Join(state, "models.v1.json"), 0700); err != nil {
				t.Fatal(err)
			}
		}
	})
	if e == nil {
		t.Fatal("publication failure not surfaced")
	}
	s, dirty, e := checkpoint.Open(state)
	if e != nil || !dirty {
		t.Fatal(e, dirty)
	}
	s.Close()
	st, e := os.Stat(filepath.Join(state, "models.v1.json"))
	if e != nil || !st.IsDir() {
		t.Fatal("foreign object removed", e)
	}
}
