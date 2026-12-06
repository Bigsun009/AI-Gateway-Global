package core

import (
	"aigateway/internal/adapter"
	"aigateway/internal/config"
	"testing"
	"time"
)

func TestPrepareConfig(t *testing.T) {
	cfg := config.Config{Unsloth: config.Endpoint{Model: config.UnslothMarker}, Hermes: config.Endpoint{Model: config.HermesMarker}, InferenceModels: []string{config.UnslothMarker}}
	v := Inspection{Unsloth: Catalog{Available: true, Models: []string{"local"}}, Hermes: Catalog{Available: true, Models: []string{"profile"}}}
	got, err := PrepareConfig(cfg, v)
	if err != nil || got.Unsloth.Model != "local" || got.Hermes.Model != "profile" || got.InferenceModels[0] != "local" || cfg.InferenceModels[0] != config.UnslothMarker {
		t.Fatal(got, err)
	}
	v.Unsloth.Models = append(v.Unsloth.Models, "other")
	if _, err := PrepareConfig(cfg, v); err == nil {
		t.Fatal("guessed among models")
	}
	cfg.Unsloth.Model = "other"
	cfg.InferenceModels = []string{"other", "local"}
	got, err = PrepareConfig(cfg, v)
	if err != nil || got.Unsloth.Model != "other" {
		t.Fatal(got, err)
	}
	cfg.Unsloth.Model = "missing"
	if _, err := PrepareConfig(cfg, v); err == nil {
		t.Fatal("replaced pin")
	}
	v.Hermes.Available = false
	if _, err := PrepareConfig(cfg, v); err == nil {
		t.Fatal("unavailable catalog accepted")
	}
}

func TestHandshakeDoesNotInventExecutionReadiness(t *testing.T) {
	v := Inspection{Unsloth: Catalog{Available: true}, Hermes: Catalog{Available: true, Missing: []string{"agent"}}, HermesCapabilities: adapter.Capabilities{State: "available", Features: map[string]bool{"chat_completions": false}}}
	h := handshake(v, time.Unix(1, 0))
	if h.Unsloth != "catalog_verified" || h.Hermes != "configured_model_missing" || h.HermesChat != "unsupported" || h.ExecutionTested {
		t.Fatal(h)
	}
	v.HermesCapabilities = adapter.Capabilities{State: "unsupported"}
	if h = handshake(v, time.Unix(1, 0)); h.HermesChat != "unknown" {
		t.Fatal(h)
	}
}
