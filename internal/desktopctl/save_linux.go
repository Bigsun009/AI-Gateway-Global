package desktopctl

import (
	"aigateway/internal/config"
	"fmt"
)

func saveConfig(path string, r config.Runtime, raw []byte) error {
	return fmt.Errorf("DPAPI configuration saving requires Windows")
}
