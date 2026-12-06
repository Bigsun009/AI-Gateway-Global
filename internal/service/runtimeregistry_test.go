package service

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/modelinspect"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func runtimeFixture(t *testing.T, d string) (string, []byte) {
	t.Helper()
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(exe)
	if e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(d, "Рантайм.exe")
	if e = os.WriteFile(p, raw, 0600); e != nil {
		t.Fatal(e)
	}
	return p, raw
}
func TestRuntimeLifecycleAndMatch(t *testing.T) {
	cfg, state, p := registryFixture(t)
	ctx := context.Background()
	m, e := RegisterModel(ctx, cfg, p, "", nil)
	if e != nil {
		t.Fatal(e)
	}
	binary, raw := runtimeFixture(t, filepath.Dir(cfg))
	pin := fmt.Sprintf("%x", sha256.Sum256(raw))
	a, e := RegisterRuntime(ctx, cfg, binary, m.Summary.RuntimeCandidate, pin, nil)
	if e != nil {
		t.Fatal(e)
	}
	list, e := ListRuntimes(cfg)
	if e != nil || len(list.Catalog.Runtimes) != 1 || list.Catalog.Runtimes[0].ID != a.ID || list.RecoveryRequired {
		t.Fatal(list, e)
	}
	v, e := VerifyRuntime(ctx, cfg, a.ID, nil)
	if e != nil || v.Status != "content_match" || v.Qualification != "not_tested" {
		t.Fatal(v, e)
	}
	match, e := MatchRuntime(ctx, cfg, m.ID, a.ID, nil)
	if e != nil || match.Status != "candidate_match_unqualified" || match.LaunchAllowed || match.MemoryEstimate != "unknown" || match.ProbePreflight == nil || match.ProbePreflight.Status != "unsupported_pair" {
		t.Fatal(match, e)
	}
	// Change the last byte without changing file size or mtime.
	st, _ := os.Stat(binary)
	raw[len(raw)-1] ^= 1
	if e = os.WriteFile(binary, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Chtimes(binary, st.ModTime(), st.ModTime()); e != nil {
		t.Fatal(e)
	}
	v, e = VerifyRuntime(ctx, cfg, a.ID, nil)
	if e != nil || v.Status != "content_changed" {
		t.Fatal(v, e)
	}
	match, e = MatchRuntime(ctx, cfg, m.ID, a.ID, nil)
	if e != nil || match.Status != "runtime_content_changed" || match.LaunchAllowed || match.ProbePreflight != nil {
		t.Fatal(match, e)
	}
	file := filepath.Join(state, "runtimes.v1.json")
	before, _ := os.ReadFile(file)
	if _, e = RegisterRuntime(ctx, cfg, binary, m.Summary.RuntimeCandidate, "", nil); e == nil {
		t.Fatal("pin bypass")
	}
	after, _ := os.ReadFile(file)
	if !bytes.Equal(before, after) {
		t.Fatal("catalog changed")
	}
	b, e := RegisterRuntime(ctx, cfg, binary, m.Summary.RuntimeCandidate, fmt.Sprintf("%x", sha256.Sum256(raw)), nil)
	if e != nil || a.ID != b.ID {
		t.Fatal(b, e)
	}
	rawModel, _ := os.ReadFile(p)
	if e = os.WriteFile(p, bytes.Replace(rawModel, []byte("Fixture"), []byte("Changed"), 1), 0600); e != nil {
		t.Fatal(e)
	}
	match, e = MatchRuntime(ctx, cfg, m.ID, a.ID, nil)
	if e != nil || match.Status != "model_content_changed" || match.ProbePreflight != nil {
		t.Fatal(match, e)
	}
	s, dirty, e := checkpoint.Open(state)
	if e != nil || dirty {
		t.Fatal(dirty, e)
	}
	defer s.Close()
	if _, e = ListRuntimes(cfg); e == nil {
		t.Fatal("owner lock bypass")
	}
}
func TestRuntimeCancellationAndInvalidBinary(t *testing.T) {
	cfg, state, _ := registryFixture(t)
	p, _ := runtimeFixture(t, filepath.Dir(cfg))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, e := RegisterRuntime(ctx, cfg, p, "llama.cpp", "", func(modelinspect.InspectionProgress) { cancel() }); e == nil {
		t.Fatal("cancel ignored")
	}
	if _, e := os.Stat(filepath.Join(state, "runtimes.v1.json")); !os.IsNotExist(e) {
		t.Fatal("published after cancellation", e)
	}
	bad := filepath.Join(filepath.Dir(cfg), "bad.exe")
	if e := os.WriteFile(bad, make([]byte, 128), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := RegisterRuntime(context.Background(), cfg, bad, "llama.cpp", "", nil); e == nil {
		t.Fatal("bad file accepted")
	}
	s, dirty, e := checkpoint.Open(state)
	if e != nil || dirty {
		t.Fatal(dirty, e)
	}
	s.Close()
}

func TestRuntimePublicationFailureQuarantines(t *testing.T) {
	cfg, state, _ := registryFixture(t)
	p, _ := runtimeFixture(t, filepath.Dir(cfg))
	path := filepath.Join(state, "runtimes.v1.json")
	made := false
	_, e := RegisterRuntime(context.Background(), cfg, p, "llama.cpp", "", func(modelinspect.InspectionProgress) {
		if !made {
			made = true
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
		}
	})
	if e == nil {
		t.Fatal("publication failure not surfaced")
	}
	s, dirty, e := checkpoint.Open(state)
	if e != nil || !dirty {
		t.Fatal(dirty, e)
	}
	s.Close()
	if st, e := os.Stat(path); e != nil || !st.IsDir() {
		t.Fatal("foreign object removed", e)
	}
}
