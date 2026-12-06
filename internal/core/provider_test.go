package core

import (
	"aigateway/internal/config"
	"context"
	"errors"
	"testing"
	"time"
)

func TestProviderSnapshotExpiry(t *testing.T) {
	c := New(config.Runtime{Config: config.Config{Version: 2, Hermes: config.Endpoint{BaseURL: "http://127.0.0.1:8888/v1", Model: "a"}}})
	now := time.Now()
	v := Inspection{Handshake: Handshake{ObservedAt: now, Unsloth: "disabled", Hermes: "catalog_verified", HermesChat: "unsupported"}}
	c.recordProviders(v)
	p := c.providerSnapshot(now)
	if p[0].Enabled || p[1].DeclaredChat != "unsupported" || p[1].ExecutionQualification != "unverified" {
		t.Fatal(p)
	}
	p[1].DeclaredChat = "advertised"
	if c.providerSnapshot(now)[1].DeclaredChat != "unsupported" {
		t.Fatal("mutable snapshot")
	}
	stale := v
	stale.Handshake.ObservedAt = now.Add(-time.Second)
	stale.Handshake.HermesChat = "advertised"
	c.recordProviders(stale)
	if c.providerSnapshot(now)[1].DeclaredChat != "unsupported" {
		t.Fatal("older observation replaced newer")
	}
	if c.providerSnapshot(now.Add(61 * time.Second))[1].CatalogState != "stale" {
		t.Fatal("TTL")
	}
	if _, e := c.Execute(context.Background(), false, []byte(`{"model":"gateway-hermes","messages":[{"role":"user","content":"test"}]}`)); !errors.Is(e, ErrCapability) {
		t.Fatal(e)
	}
	if c.Status().Uncertain || len(c.TaskSnapshot().Recent) != 0 {
		t.Fatal("capability gate mutated state")
	}
}

func TestModelRouteCatalogEvidence(t *testing.T) {
	c := New(config.Runtime{Config: config.Config{Version: 2, Unsloth: config.Endpoint{BaseURL: "http://127.0.0.1:8888/v1", Model: "m"}}})
	now := time.Now()
	c.recordProviders(Inspection{Handshake: Handshake{ObservedAt: now.Add(-2 * time.Minute), Unsloth: "catalog_verified"}})
	got := c.ModelRoutes()
	if len(got) != 1 || got[0].CatalogState != "stale" || got[0].RuntimeState != "unknown" || got[0].CatalogObservedAt == "" {
		t.Fatal(got)
	}
	c.recordProviders(Inspection{Handshake: Handshake{ObservedAt: now, Unsloth: "catalog_verified"}})
	got = c.ModelRoutes()
	if len(got) != 1 || got[0].Alias != config.ChatAlias || got[0].CatalogState != "catalog_verified" || got[0].ExecutionQualification != "unverified" || got[0].ModelState != "configured_target_not_verified" {
		t.Fatal(got)
	}
}
