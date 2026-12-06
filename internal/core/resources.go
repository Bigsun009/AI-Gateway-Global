package core

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/core/subengine/resource"
	"aigateway/internal/core/subengine/telemetry"
	"aigateway/internal/core/subengine/telemetry/gpu"
	"context"
	"time"
)

// Direct chat reserves UI+model; agent reserves UI+agent and leaves the
// model slot available to its callback. No new concurrency is enabled.
func routeBudget(infer, agent bool) resource.Budget {
	var b resource.Budget
	if !infer {
		b[resource.UI] = 1
	}
	if agent {
		b[resource.Agent] = 1
	} else {
		b[resource.Model] = 1
	}
	return b
}

// ResourceSnapshot is passive; it never probes the OS or remote providers.
type RecoveryBlocker struct {
	TaskID string `json:"task_id"`
	Route  string `json:"route"`
	Phase  string `json:"phase"`
}
type ResourceSnapshot struct {
	resource.Snapshot
	RecoveryRequired     bool                   `json:"global_recovery_required"`
	TransitionInProgress bool                   `json:"transition_in_progress"`
	Queue                resource.QueueSnapshot `json:"queue"`
	RecoveryScope        string                 `json:"recovery_scope"`
	RecoveryEvidence     string                 `json:"recovery_evidence"`
	DurableBlockers      []RecoveryBlocker      `json:"durable_blockers"`
	HostRAMGuard         hostRAMCheck           `json:"host_ram_guard"`
}

func (c *Core) ResourceSnapshot() ResourceSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.resources.Snapshot(time.Now())
	s.QueueCapacity = resource.MaxWaiters
	v := ResourceSnapshot{Snapshot: s, RecoveryRequired: c.state.Uncertain, TransitionInProgress: c.transitioning, Queue: c.queue.Snapshot(), RecoveryScope: "none", RecoveryEvidence: "not_available", DurableBlockers: []RecoveryBlocker{}}
	v.HostRAMGuard = c.hostGuard
	v.HostRAMGuard.FloorMiB = c.cfg.HostRAMFloorMiB
	if v.HostRAMGuard.State == "" {
		v.HostRAMGuard.State = "not_checked"
		if v.HostRAMGuard.FloorMiB == 0 {
			v.HostRAMGuard.State = "disabled"
		}
	}
	if c.state.Uncertain {
		v.RecoveryScope = "global"
	}
	if journal, ok := c.checkpoint.(interface{ Snapshot() checkpoint.Snapshot }); ok {
		j := journal.Snapshot()
		if j.Version == 2 {
			v.RecoveryEvidence = "last_durable_snapshot"
			for _, r := range j.Records {
				if r.Phase == "intent" || r.Phase == "uncertain" {
					v.DurableBlockers = append(v.DurableBlockers, RecoveryBlocker{r.ID, r.Route, r.Phase})
				}
			}
		}
	}
	return v
}

// Telemetry is sampled without the Core state mutex.
func (c *Core) Telemetry() telemetry.Snapshot { return c.telemetry.Sample() }

// GPUTelemetry is an independent passive observation, never admission evidence.
func (c *Core) GPUTelemetry(ctx context.Context) gpu.Snapshot { return c.gpuTelemetry.Sample(ctx) }
