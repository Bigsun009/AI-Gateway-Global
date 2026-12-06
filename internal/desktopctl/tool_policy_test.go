package desktopctl

import (
	"aigateway/internal/agp"
	"aigateway/internal/config"
	"aigateway/internal/toolpolicy"
	"reflect"
	"testing"
)

func TestConfigWirePreservesToolLimits(t *testing.T) {
	l := toolpolicy.Limits{CPUPercent: 5, MemoryMiB: 512, Processes: 2}
	for _, p := range []*toolpolicy.Limits{nil, &l} {
		c := config.Config{Version: 2, Listen: "127.0.0.1:8765", ToolLimits: p, HostRAMFloorMiB: 2048, InferenceModels: []string{}}
		var e agp.Encoder
		putConfig(&e, c)
		b, err := e.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		d := agp.Decode(b)
		got := getConfig(&d)
		if err = d.End(); err != nil || !reflect.DeepEqual(c, got) {
			t.Fatal(got, err)
		}
	}
}
