package desktop

import (
	"aigateway/internal/config"
	"aigateway/internal/core"
	"fmt"
	"reflect"
	"testing"
)

func TestSelectCatalogModel(t *testing.T) {
	cfg := config.Config{Version: 2, Unsloth: config.Endpoint{BaseURL: "http://127.0.0.1:8888/v1", Model: config.UnslothMarker}, InferenceModels: []string{config.UnslothMarker, "old"}}
	cat := core.Catalog{Available: true, Models: []string{"new", "other", config.ChatAlias, config.LegacyChatAlias, config.AgentAlias}}
	next, e := selectCatalogModel(cfg, cat, false, "new")
	if e != nil || next.Unsloth.Model != "new" || !reflect.DeepEqual(next.InferenceModels, []string{"old", "new"}) {
		t.Fatalf("unexpected: %+v %v", next, e)
	}
	if cfg.Unsloth.Model != config.UnslothMarker || cfg.InferenceModels[0] != config.UnslothMarker {
		t.Fatal("mutated original")
	}
	for _, id := range []string{"absent", config.ChatAlias, config.LegacyChatAlias, config.AgentAlias} {
		if _, e := selectCatalogModel(cfg, cat, false, id); e == nil {
			t.Fatalf("accepted %q", id)
		}
	}
	if _, e := selectCatalogModel(cfg, core.Catalog{Models: cat.Models}, false, "new"); e == nil {
		t.Fatal("unavailable catalog accepted")
	}
	if _, e := selectCatalogModel(cfg, cat, true, "new"); e == nil {
		t.Fatal("disabled agent accepted")
	}
	cfg.Hermes = config.Endpoint{BaseURL: "http://127.0.0.1:9999/v1", Model: "old"}
	next, e = selectCatalogModel(cfg, cat, true, "new")
	if e != nil || next.Hermes.Model != "new" || !reflect.DeepEqual(next.InferenceModels, cfg.InferenceModels) {
		t.Fatal("agent selection changed model permissions")
	}
	cfg.InferenceModels = nil
	for i := 0; i < 32; i++ {
		cfg.InferenceModels = append(cfg.InferenceModels, fmt.Sprint(i))
	}
	if _, e := selectCatalogModel(cfg, cat, false, "new"); e == nil {
		t.Fatal("expanded full permissions")
	}
	if catalogIdentity("endpoint", "key") == catalogIdentity("endpoint", "newkey") || catalogIdentity("endpoint", "key") == catalogIdentity("newendpoint", "key") {
		t.Fatal("identity not bound")
	}
}
