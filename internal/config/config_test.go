package config

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func sample() Config {
	return Config{Version: 1, Listen: "127.0.0.1:8765", UIKeyEnv: "UI", InferenceKeyEnv: "INF", Unsloth: Endpoint{"http://127.0.0.1:8888/v1", "U", "model-a"}, Hermes: Endpoint{"http://127.0.0.1:8642/v1", "H", "agent"}, InferenceModels: []string{"model-a"}, TimeoutSeconds: 60}
}
func env(s string) string { return s + "-long-test-secret-123456789" }
func TestConfigValidation(t *testing.T) {
	if _, e := Validate(sample(), env); e != nil {
		t.Fatal(e)
	}
	cases := []func(*Config){func(c *Config) { c.Listen = "0.0.0.0:8765" }, func(c *Config) { c.Unsloth.BaseURL = "http://127.0.0.1:8765/v1" }, func(c *Config) { c.Unsloth.BaseURL = "http://example.org:8888/v1" }, func(c *Config) { c.Hermes.BaseURL = "http://127.0.0.1:8642/v1?x=1" }, func(c *Config) { c.InferenceModels = []string{"gateway-hermes"} }, func(c *Config) { c.TimeoutSeconds = 0 }, func(c *Config) { c.InferenceKeyEnv = c.UIKeyEnv }}
	for i, f := range cases {
		c := sample()
		f(&c)
		if _, e := Validate(c, env); e == nil {
			t.Errorf("accepted case %d", i)
		}
	}
}

func TestWriteNew(t *testing.T) {
	p := filepath.Join(t.TempDir(), "настройки.cfg")
	c := sample()
	if err := WriteNew(p, c); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	c.Listen = "127.0.0.1:1111"
	if err := WriteNew(p, c); err == nil {
		t.Fatal("overwrote config")
	}
	after, err := os.ReadFile(p)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal(err)
	}
}

func TestExternalLaunchOptIn(t *testing.T) {
	c := sample()
	c.AutoLaunch = true
	if _, e := Validate(c, env); e == nil {
		t.Fatal("auto launch without target")
	}
	c.UnslothLaunch = filepath.Join(t.TempDir(), "Unsloth.exe")
	if _, e := Validate(c, env); e != nil {
		t.Fatal(e)
	}
	c.HermesLaunch = "cmd.exe /c Hermes.exe"
	if _, e := Validate(c, env); e == nil {
		t.Fatal("command accepted as launch path")
	}
}

func TestReservedPublicModelIDs(t *testing.T) {
	if ChatAlias != "AI Gateway" {
		t.Fatalf("public ID = %q", ChatAlias)
	}
	for _, id := range []string{ChatAlias, LegacyChatAlias, AgentAlias} {
		c := sample()
		c.Unsloth.Model = id
		if _, err := Validate(c, env); err == nil {
			t.Fatalf("reserved upstream ID accepted: %q", id)
		}
		c = sample()
		c.InferenceModels = []string{id}
		if _, err := Validate(c, env); err == nil {
			t.Fatalf("reserved inference ID accepted: %q", id)
		}
	}
}
