package config

import (
	"aigateway/internal/toolpolicy"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
)

func TestToolLimitsConfigRoundtrip(t *testing.T) {
	c := sample()
	l := toolpolicy.Limits{CPUPercent: 12, MemoryMiB: 768, Processes: 3}
	c.ToolLimits = &l
	p := filepath.Join(t.TempDir(), "настройки.cfg")
	if e := WriteNew(p, c); e != nil {
		t.Fatal(e)
	}
	got, e := Read(p)
	if e != nil || !reflect.DeepEqual(got, c) {
		t.Fatal(got, e)
	}
	r, e := Validate(got, env)
	if e != nil || *r.ToolLimits != l {
		t.Fatal(r, e)
	}
	c.ToolLimits = nil
	b, e := json.Marshal(c)
	if e != nil {
		t.Fatal(e)
	}
	got, e = Decode(b)
	if e != nil || got.ToolLimits != nil {
		t.Fatal(got, e)
	}
}
func TestToolLimitsInvalidConfig(t *testing.T) {
	for _, s := range []string{`{"tool_limits":{}}`, `{"tool_limits":{"cpu_percent":10,"memory_mib":512,"processes":2,"proceſſes":8}}`, `{"tool_limits":{"cpu_percent":0,"memory_mib":512,"processes":2}}`, `{"tool_limits":{"cpu_percent":10,"memory_mib":512,"processes":9}}`, `{"tool_limits":{"cpu_percent":10,"memory_mib":512,"processes":2,"extra":1}}`, `{"tool_limits":{"cpu_percent":5,"CPU_PERCENT":25,"memory_mib":512,"processes":2}}`, `{"tool_limits":{"cpu_percent":10,"memory_mib":512,"processes":2},"Tool_Limits":null}`, `{"tool_limits":{"cpu_percent":1.5,"memory_mib":512,"processes":2}}`} {
		if _, e := Decode([]byte(s)); e == nil {
			t.Fatal(s)
		}
	}
	c := sample()
	c.ToolLimits = &toolpolicy.Limits{}
	if _, e := Validate(c, env); e == nil {
		t.Fatal("invalid policy allowed")
	}
}

func TestHostRAMFloorConfig(t *testing.T) {
	for _, s := range []string{`{"host_ram_floor_mib":null}`, `{"host_ram_floor_mib":-1}`, `{"host_ram_floor_mib":1048577}`, `{"host_ram_floor_mib":1.5}`, `{"host_ram_floor_mib":"512"}`, `{"host_ram_floor_mib":512,"Host_RAM_Floor_MiB":0}`} {
		if _, e := Decode([]byte(s)); e == nil {
			t.Fatal(s)
		}
	}
	c := sample()
	c.HostRAMFloorMiB = 2048
	b, e := json.Marshal(c)
	if e != nil {
		t.Fatal(e)
	}
	r, e := Decode(b)
	if e != nil || r.HostRAMFloorMiB != 2048 {
		t.Fatal(r, e)
	}
	if _, e = Validate(r, env); e != nil {
		t.Fatal(e)
	}
}
