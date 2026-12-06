package core

import (
	"aigateway/internal/config"
	"aigateway/internal/core/subengine/telemetry"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestHostRAMGuardBeforeIntent(t *testing.T) {
	s := &memoryStore{}
	c := NewPersistent(config.Runtime{Config: config.Config{HostRAMFloorMiB: 512}}, s, false)
	for _, m := range []*telemetry.Memory{nil, {Total: 1024, Available: 2048}, {Total: 1 << 30, Available: 511 << 20}} {
		c.hostMemory = func() *telemetry.Memory { return m }
		if _, e := c.admit(false, false); !errors.Is(e, ErrHostRAM) {
			t.Fatal(e)
		}
		if s.writes != 0 || len(c.ResourceSnapshot().Leases) != 0 || c.Status().Uncertain {
			t.Fatal("guard wrote intent or quarantined")
		}
	}
	c.hostMemory = func() *telemetry.Memory { return &telemetry.Memory{Total: 1 << 30, Available: 512 << 20} }
	_, done, e := c.admitTask(false, false, time.Time{})
	if e != nil {
		t.Fatal(e)
	}
	done("")
	if c.ResourceSnapshot().HostRAMGuard.State != "allowed" || s.writes != 2 {
		t.Fatal(c.ResourceSnapshot())
	}
}
func TestHostRAMGuardRechecksBeforeDispatch(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(500) }))
	defer srv.Close()
	s := &memoryStore{}
	c := NewPersistent(config.Runtime{Config: config.Config{HostRAMFloorMiB: 512, Unsloth: config.Endpoint{BaseURL: srv.URL + "/v1", Model: "m"}, InferenceModels: []string{"m"}}}, s, false)
	samples := 0
	c.hostMemory = func() *telemetry.Memory {
		samples++
		if samples == 1 {
			return &telemetry.Memory{Total: 1 << 30, Available: 1 << 30}
		}
		return &telemetry.Memory{Total: 1 << 30, Available: 0}
	}
	_, e := c.Execute(context.Background(), false, []byte(`{"model":"AI Gateway","messages":[{"role":"user","content":"test"}]}`))
	if !errors.Is(e, ErrHostRAM) || calls.Load() != 0 || s.writes != 2 || s.dirty || c.Status().Uncertain || len(c.ResourceSnapshot().Leases) != 0 {
		t.Fatal(e, calls.Load(), s, c.ResourceSnapshot())
	}
}
func TestHostRAMGuardDisabledDoesNotSample(t *testing.T) {
	c := New(config.Runtime{})
	c.hostMemory = func() *telemetry.Memory { panic("disabled policy sampled") }
	done, e := c.admit(false, false)
	if e != nil {
		t.Fatal(e)
	}
	done("")
	if c.ResourceSnapshot().HostRAMGuard.State != "disabled" {
		t.Fatal(c.ResourceSnapshot())
	}
}

func TestHostRAMGuardSettlementFailure(t *testing.T) {
	s := &memoryStore{}
	c := NewPersistent(config.Runtime{Config: config.Config{HostRAMFloorMiB: 512, Unsloth: config.Endpoint{BaseURL: "http://127.0.0.1:1/v1", Model: "m"}, InferenceModels: []string{"m"}}}, s, false)
	c.hostMemory = func() *telemetry.Memory {
		if s.writes == 0 {
			return &telemetry.Memory{Total: 1 << 30, Available: 1 << 30}
		}
		s.fail = true
		return nil
	}
	_, e := c.Execute(context.Background(), false, []byte(`{"model":"AI Gateway","messages":[{"role":"user","content":"test"}]}`))
	if !errors.Is(e, ErrStorage) || !c.Status().Uncertain || len(c.ResourceSnapshot().Leases) != 1 || c.ResourceSnapshot().Leases[0].Phase != "quarantined" {
		t.Fatal(e, c.ResourceSnapshot())
	}
}
func TestHostRAMGuardOfflineTool(t *testing.T) {
	_, s := offlineFixture(t)
	c := NewOfflineToolCoreWithPolicy(s, false, 512)
	c.hostMemory = func() *telemetry.Memory { return nil }
	before := len(s.Snapshot().Records)
	if e := c.RunToolTask(context.Background(), func(context.Context) bool { t.Fatal("low RAM tool dispatch"); return true }); !errors.Is(e, ErrHostRAM) {
		t.Fatal(e)
	}
	if len(s.Snapshot().Records) != before || s.Snapshot().Dirty() {
		t.Fatal(s.Snapshot())
	}
	samples := 0
	c.hostMemory = func() *telemetry.Memory {
		samples++
		if samples == 1 {
			return &telemetry.Memory{Total: 1 << 30, Available: 1 << 30}
		}
		return nil
	}
	if e := c.RunToolTask(context.Background(), func(context.Context) bool { t.Fatal("low RAM tool dispatch after intent"); return true }); !errors.Is(e, ErrHostRAM) {
		t.Fatal(e)
	}
	j := s.Snapshot()
	if j.Dirty() || len(j.Records) != before+1 || j.Records[len(j.Records)-1].Phase != "settled" {
		t.Fatal(j)
	}
}
