// Package telemetry observes OS counters; it never grants resources or claims
// enforcement. Sampling is on demand, with no background process or downloads.
package telemetry

import (
	"runtime"
	"sync"
	"time"
)

type Memory struct {
	Total     uint64 `json:"total_bytes"`
	Available uint64 `json:"available_bytes"`
}
type CPU struct {
	Logical       int      `json:"logical_cpus_available_to_process"`
	Utilization   *float64 `json:"host_busy_percent,omitempty"`
	ProcessTimeNS *uint64  `json:"process_cpu_time_ns,omitempty"`
}

// Commit is system-wide committed virtual memory, not physical RAM or paging activity.
type Commit struct {
	Limit uint64 `json:"limit_bytes"`
	Used  uint64 `json:"used_bytes"`
	Peak  uint64 `json:"peak_bytes"`
}
type ProcessMetrics struct {
	PrivateCommit *uint64  `json:"private_commit_bytes,omitempty"`
	PeakCommit    *uint64  `json:"peak_commit_bytes,omitempty"`
	PeakRSS       *uint64  `json:"peak_resident_bytes,omitempty"`
	Handles       *uint64  `json:"handle_count,omitempty"`
	CPUPercent    *float64 `json:"cpu_percent_of_available_logical_cpus,omitempty"`
}
type Snapshot struct {
	Version    int            `json:"version"`
	ObservedAt time.Time      `json:"observed_at"`
	Source     string         `json:"source"`
	CPU        CPU            `json:"cpu"`
	RAM        *Memory        `json:"host_ram,omitempty"`
	ProcessRSS *uint64        `json:"process_resident_bytes,omitempty"`
	Commit     *Commit        `json:"system_commit,omitempty"`
	Process    ProcessMetrics `json:"process_metrics"`
	GPU        string         `json:"gpu"`
	VRAM       string         `json:"vram"`
	Policy     string         `json:"policy"`
}
type raw struct {
	total, idle  uint64
	cpuOK        bool
	ram          *Memory
	rss, process *uint64
	commit       *Commit
	metrics      ProcessMetrics
}
type Sampler struct {
	mu       sync.Mutex
	previous raw
	at       time.Time
	cached   Snapshot
	read     func() raw
}

func New() *Sampler { return &Sampler{read: readOS} }
func (s *Sampler) Sample() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if !s.at.IsZero() && now.Sub(s.at) < time.Second {
		return clone(s.cached)
	}
	r := s.read()
	v := Snapshot{Version: 1, ObservedAt: now.UTC(), Source: runtime.GOOS, CPU: CPU{Logical: runtime.NumCPU(), ProcessTimeNS: r.process}, RAM: r.ram, ProcessRSS: r.rss, Commit: r.commit, Process: r.metrics, GPU: "not_observed", VRAM: "not_observed", Policy: "observation_only_not_a_resource_limit"}
	if r.cpuOK && s.previous.cpuOK && r.total > s.previous.total && r.idle >= s.previous.idle {
		dt, di := r.total-s.previous.total, r.idle-s.previous.idle
		if di <= dt {
			x := 100 * float64(dt-di) / float64(dt)
			v.CPU.Utilization = &x
		}
	}
	// Normalize process CPU time by elapsed monotonic time and CPU count.
	if r.process != nil && s.previous.process != nil && !s.at.IsZero() && *r.process >= *s.previous.process {
		elapsed := now.Sub(s.at)
		if elapsed > 0 && v.CPU.Logical > 0 {
			x := 100 * float64(*r.process-*s.previous.process) / (float64(elapsed.Nanoseconds()) * float64(v.CPU.Logical))
			if x >= 0 && x <= 100 {
				v.Process.CPUPercent = &x
			}
		}
	}
	s.previous = r
	s.at = now
	s.cached = v
	return clone(v)
}
func commitPages(total, limit, peak, page uint64) *Commit {
	if page == 0 || limit == 0 || total > limit || peak < total || limit > ^uint64(0)/page || peak > ^uint64(0)/page {
		return nil
	}
	return &Commit{Limit: limit * page, Used: total * page, Peak: peak * page}
}
func copyU64(v *uint64) *uint64 {
	if v == nil {
		return nil
	}
	x := *v
	return &x
}
func clone(v Snapshot) Snapshot {
	if v.Commit != nil {
		x := *v.Commit
		v.Commit = &x
	}
	v.Process.PrivateCommit = copyU64(v.Process.PrivateCommit)
	v.Process.PeakCommit = copyU64(v.Process.PeakCommit)
	v.Process.PeakRSS = copyU64(v.Process.PeakRSS)
	v.Process.Handles = copyU64(v.Process.Handles)
	if v.Process.CPUPercent != nil {
		x := *v.Process.CPUPercent
		v.Process.CPUPercent = &x
	}
	if v.RAM != nil {
		x := *v.RAM
		v.RAM = &x
	}
	if v.ProcessRSS != nil {
		x := *v.ProcessRSS
		v.ProcessRSS = &x
	}
	if v.CPU.ProcessTimeNS != nil {
		x := *v.CPU.ProcessTimeNS
		v.CPU.ProcessTimeNS = &x
	}
	if v.CPU.Utilization != nil {
		x := *v.CPU.Utilization
		v.CPU.Utilization = &x
	}
	return v
}

// ReadHostMemory obtains a fresh OS observation independently of the diagnostic cache.
func ReadHostMemory() *Memory { return readHostMemory() }
