package desktopctl

import "aigateway/internal/config"

func saveConfig(path string, r config.Runtime, raw []byte) error {
	return config.SaveDesktop(path, r.Config, map[string]string{r.UIKeyEnv: r.UIKey, r.InferenceKeyEnv: r.InferenceKey, r.Unsloth.KeyEnv: r.UnslothKey, r.Hermes.KeyEnv: r.HermesKey}, raw)
}
