package core

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/config"
	"path/filepath"
	"testing"
)

func TestResourceRecoveryEvidenceAfterRestart(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	s, _, err := checkpoint.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Apply(checkpoint.Change{Kind: "recover"}); err != nil {
		t.Fatal(err)
	}
	id := "0123456789abcdef0123456789abcdef"
	if err = s.Apply(checkpoint.Change{Kind: "begin", ID: id, Route: "chat", Binding: "session_unverified", Dirty: true}); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, dirty, err := checkpoint.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c := NewPersistent(config.Runtime{Config: config.Config{Version: 2}}, s, dirty)
	got := c.ResourceSnapshot()
	if !got.RecoveryRequired || got.RecoveryScope != "global" || got.RecoveryEvidence != "last_durable_snapshot" || len(got.DurableBlockers) != 1 || got.DurableBlockers[0].TaskID != id || got.DurableBlockers[0].Phase != "intent" || len(got.Leases) != 0 {
		t.Fatal(got)
	}
	if err = c.Recover(); err != nil {
		t.Fatal(err)
	}
	got = c.ResourceSnapshot()
	if got.RecoveryRequired || got.RecoveryScope != "none" || len(got.DurableBlockers) != 0 {
		t.Fatal(got)
	}
}
