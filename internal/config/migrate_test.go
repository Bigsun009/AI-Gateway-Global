package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestOptionalProviders(t *testing.T) {
	for _, model := range []bool{true, false} {
		c := sample()
		c.Version = 2
		if model {
			c.Hermes.BaseURL = ""
		} else {
			c.Unsloth.BaseURL = ""
			c.InferenceModels = nil
		}
		r, e := Validate(c, func(k string) string {
			if model && k == "H" || !model && k == "U" {
				return ""
			}
			return env(k)
		})
		if e != nil || r.ModelEnabled() != model || r.AgentEnabled() == model {
			t.Fatal(model, e)
		}
		if model && r.HermesKey != "" || !model && r.UnslothKey != "" {
			t.Fatal("disabled credential")
		}
		c.Version = 1
		if _, e = Validate(c, env); e == nil {
			t.Fatal("v1 accepted disabled")
		}
	}
	c := sample()
	c.Version = 2
	c.Unsloth.BaseURL = ""
	c.Hermes.BaseURL = ""
	if _, e := Validate(c, env); e == nil {
		t.Fatal("accepted no provider")
	}
	c = sample()
	c.Version = 2
	c.Hermes.BaseURL = ""
	c.HermesLaunch = filepath.Join(t.TempDir(), "Hermes.exe")
	if _, e := Validate(c, env); e == nil {
		t.Fatal("disabled launch")
	}
}
func TestMigrationPreservesOriginal(t *testing.T) {
	c := sample()
	for _, k := range []string{c.UIKeyEnv, c.InferenceKeyEnv, c.Unsloth.KeyEnv, c.Hermes.KeyEnv} {
		t.Setenv(k, env(k))
	}
	d := t.TempDir()
	a, b := filepath.Join(d, "старый.cfg"), filepath.Join(d, "новый.cfg")
	if e := WriteNew(a, c); e != nil {
		t.Fatal(e)
	}
	before, _ := os.ReadFile(a)
	if e := MigrateV2(a, b); e != nil {
		t.Fatal(e)
	}
	v, e := Read(b)
	c.Version = 2
	if e != nil || !reflect.DeepEqual(c, v) {
		t.Fatal(v, e)
	}
	original, _ := os.ReadFile(b)
	if e = MigrateV2(a, b); e == nil {
		t.Fatal("overwrote destination")
	}
	after, _ := os.ReadFile(b)
	old, _ := os.ReadFile(a)
	if string(after) != string(original) || string(old) != string(before) {
		t.Fatal("changed source/destination")
	}
	if e = os.WriteFile(a, []byte("{bad"), 0600); e != nil {
		t.Fatal(e)
	}
	bad := filepath.Join(d, "bad.cfg")
	if e = MigrateV2(a, bad); e == nil {
		t.Fatal("corruption accepted")
	}
	if _, e = os.Stat(bad); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
