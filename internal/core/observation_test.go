package core

import (
	"aigateway/internal/config"
	"aigateway/internal/core/subengine/telemetry"
	"aigateway/internal/core/subengine/telemetry/gpu"
	"testing"
)

func TestObservationSourcesSharedAcrossCoreGenerations(t *testing.T) {
	h, g := telemetry.New(), gpu.New()
	a := NewPersistentWithObservation(config.Runtime{}, nil, false, h, g)
	b := NewPersistentWithObservation(config.Runtime{}, nil, false, h, g)
	if a.telemetry != h || b.telemetry != h || a.gpuTelemetry != g || b.gpuTelemetry != g {
		t.Fatal("observation controllers replaced across restart")
	}
	c := NewPersistent(config.Runtime{}, nil, false)
	if c.telemetry == nil || c.gpuTelemetry == nil || c.telemetry == h || c.gpuTelemetry == g {
		t.Fatal("standalone controller not isolated")
	}
}
