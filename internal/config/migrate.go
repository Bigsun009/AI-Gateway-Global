package config

import (
	"aigateway/internal/durable"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// MigrateV2 creates a new file without changing the original, DPAPI envelope,
// credential references or model pins. A hard-link publishes only a fully
// written, synced file; unsupported filesystems fail rather than overwrite.
func MigrateV2(source, destination string) error {
	c, e := Read(source)
	if e != nil {
		return e
	}
	if c.Version != 1 {
		return fmt.Errorf("migration requires v1 config")
	}
	if _, e = Resolve(c); e != nil {
		return e
	}
	c.Version = 2
	if _, e = Resolve(c); e != nil {
		return e
	}
	b, e := json.MarshalIndent(c, "", "  ")
	if e != nil {
		return e
	}
	b = append(b, '\n')
	if len(b) > 65536 {
		return fmt.Errorf("config exceeds 64 KiB")
	}
	dir := filepath.Dir(destination)
	f, e := os.CreateTemp(dir, ".gateway-migrate-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	if e = os.Link(f.Name(), destination); e != nil {
		return e
	}
	return durable.SyncDir(dir)
}
