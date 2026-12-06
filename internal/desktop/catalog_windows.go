package desktop

import (
	"aigateway/internal/config"
	"aigateway/internal/core"
	"strings"
)

func (a *desktop) canChooseCatalog(idx int, id string, c core.Catalog) bool {
	if a.working || a.quitting || a.snapshot.Running || !a.configOK || !c.Available || !selectableID(id) {
		return false
	}
	endpoint := a.cfg.Unsloth
	if idx == 1 {
		endpoint = a.cfg.Hermes
		if !a.cfg.AgentEnabled() {
			return false
		}
	} else if !a.cfg.ModelEnabled() {
		return false
	}
	return a.catalogIdentities[idx] == catalogIdentity(endpoint.BaseURL, a.keys[endpoint.KeyEnv])
}
func (a *desktop) chooseCatalog(idx int, id string) {
	if a.report == nil {
		return
	}
	c := a.report.Unsloth
	if idx == 1 {
		c = a.report.Hermes
	}
	if !a.canChooseCatalog(idx, id, c) {
		a.status = "Catalog is stale or gateway is running. Check again."
		a.refresh()
		return
	}
	r, err := a.candidate()
	if err == nil {
		var next config.Config
		next, err = selectCatalogModel(r.Config, c, idx == 1, id)
		if err == nil {
			_, err = config.Validate(next, func(k string) string { return a.keys[k] })
		}
		if err == nil {
			a.cfg = next
			a.modelList = strings.Join(next.InferenceModels, "\n")
			a.edited = true
			if a.page != pageModels {
				a.page = 1
			}
			a.status = "ID selected from catalog. Review and save settings. Model loading was not tested."
		}
	}
	if err != nil {
		a.status = "ID unchanged: " + err.Error()
	}
	a.refresh()
}
