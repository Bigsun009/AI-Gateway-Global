package desktop

import (
	"aigateway/internal/config"
	"aigateway/internal/core"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
)

// The observation is bound to the exact endpoint and credential used by the
// controller. Changing either invalidates selection without storing secrets.
func catalogIdentity(endpoint, key string) [32]byte {
	return sha256.Sum256([]byte(endpoint + "\x00" + key))
}
func selectableID(id string) bool {
	return id != "" && len(id) <= 512 && strings.TrimSpace(id) == id && !strings.ContainsAny(id, "\r\n\x00") && !config.IsChatAlias(id) && id != config.AgentAlias && id != config.UnslothMarker && id != config.HermesMarker
}

// Only the explicitly selected ID changes. Existing non-template permissions
// are preserved; never silently expand to the entire advertised catalog.
func selectCatalogModel(c config.Config, observed core.Catalog, agent bool, id string) (config.Config, error) {
	if !observed.Available || !slices.Contains(observed.Models, id) || !selectableID(id) {
		return c, fmt.Errorf("ID is reserved or absent from the verified catalog")
	}
	if agent {
		if !c.AgentEnabled() {
			return c, fmt.Errorf("agent provider disabled")
		}
		c.Hermes.Model = id
		return c, nil
	}
	if !c.ModelEnabled() {
		return c, fmt.Errorf("model provider disabled")
	}
	models := make([]string, 0, len(c.InferenceModels)+1)
	for _, m := range c.InferenceModels {
		if m != config.UnslothMarker {
			models = append(models, m)
		}
	}
	if !slices.Contains(models, id) {
		if len(models) >= 32 {
			return c, fmt.Errorf("allowed ID list is full (32); edit it in settings")
		}
		models = append(models, id)
	}
	c.Unsloth.Model = id
	c.InferenceModels = models
	return c, nil
}
