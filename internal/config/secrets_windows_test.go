package config

import (
	"aigateway/internal/toolpolicy"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestDPAPIAndDesktopSave(t *testing.T) {
	c := sample()
	limits := toolpolicy.Limits{CPUPercent: 12, MemoryMiB: 512, Processes: 3}
	c.ToolLimits = &limits
	keys := map[string]string{}
	for _, k := range []string{c.UIKeyEnv, c.InferenceKeyEnv, c.Unsloth.KeyEnv, c.Hermes.KeyEnv} {
		keys[k] = env(k)
	}
	p := filepath.Join(t.TempDir(), "настройки.cfg")
	if e := SaveDesktop(p, c, keys, nil); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	for _, k := range keys {
		if bytes.Contains(b, []byte(k)) {
			t.Fatal("plaintext key saved")
		}
	}
	r, e := Load(p)
	if e != nil || r.UIKey != keys[c.UIKeyEnv] || r.ToolLimits == nil || *r.ToolLimits != limits {
		t.Fatal("roundtrip failed", e)
	}
	c.TimeoutSeconds = 120
	if e = SaveDesktop(p, c, keys, b); e != nil {
		t.Fatal(e)
	}
	if e = SaveDesktop(p, c, keys, b); e == nil {
		t.Fatal("stale config overwrote current")
	}
	if e = SaveDesktop(p, c, keys, nil); e == nil {
		t.Fatal("first-save overwrote current")
	}
}
