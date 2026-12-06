// Package resource provides atomic logical reservations, not physical quotas.
package resource

import (
	"errors"
	"sync"
	"time"
)

type Kind uint8

const (
	UI Kind = iota
	Model
	Agent
	Build
	CPUThreads
	RAMBytes
	VRAMBytes
	GPUSlots
	DiskBytes
	DiskIOSlots
	NetworkSlots
	Tokens
	count
)

var names = [count]string{"ui_slots", "model_slots", "agent_slots", "build_slots", "cpu_threads", "ram_bytes", "vram_bytes", "gpu_slots", "disk_bytes", "disk_io_slots", "network_slots", "tokens"}

const MaxLeases = 64

var ErrCapacity = errors.New("resource capacity exhausted or unknown")
var ErrInvalid = errors.New("invalid resource reservation")
var ErrExpired = errors.New("resource deadline expired")

type Budget [count]uint64
type Limit struct {
	Known    bool
	Capacity uint64
}
type Limits [count]Limit
type phase uint8

const (
	reserved phase = iota
	dispatched
	quarantined
)

type entry struct {
	id                 string
	deadline           time.Time
	demand             Budget
	phase              phase
	devices            []DeviceReservation
	reservedAt         time.Time
	observationExpires time.Time
}
type Manager struct {
	mu      sync.Mutex
	limits  Limits
	used    Budget
	entries [MaxLeases]entry
}

func New(l Limits) *Manager { return &Manager{limits: l} }
func LegacyLimits() Limits {
	var l Limits
	for _, k := range []Kind{UI, Model, Agent} {
		l[k] = Limit{true, 1}
	}
	l[Build] = Limit{true, 0}
	return l
}

// Reserve is all-or-nothing, fail-fast. Expiry never reclaims a live lease.
func (m *Manager) Reserve(id string, deadline, now time.Time, b Budget) error {
	if id == "" || len(id) > 64 || b == (Budget{}) {
		return ErrInvalid
	}
	if !deadline.IsZero() && !now.Before(deadline) {
		return ErrExpired
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// A generic memory request has no fresh placement observation. While a
	// wave lease is held, do not let such a request consume its observed RAM
	// budget or bypass device-specific VRAM accounting.
	for _, e := range m.entries {
		if (b[RAMBytes] > 0 && !e.observationExpires.IsZero()) || (b[VRAMBytes] > 0 && len(e.devices) > 0) {
			return ErrCapacity
		}
	}
	return m.reserveLocked(id, deadline, b, nil, time.Time{}, time.Time{})
}

func (m *Manager) reserveLocked(id string, deadline time.Time, b Budget, devices []DeviceReservation, reservedAt, observationExpires time.Time) error {
	free := -1
	for i, e := range m.entries {
		if e.id == id {
			return ErrInvalid
		}
		if e.id == "" && free < 0 {
			free = i
		}
	}
	if free < 0 {
		return ErrCapacity
	}
	for k, n := range b {
		l := m.limits[k]
		if n > 0 && (!l.Known || m.used[k] > l.Capacity || n > l.Capacity-m.used[k]) {
			return ErrCapacity
		}
	}
	for k, n := range b {
		m.used[k] += n
	}
	m.entries[free] = entry{id: id, deadline: deadline, demand: b, phase: reserved, devices: devices, reservedAt: reservedAt, observationExpires: observationExpires}
	return nil
}
func (m *Manager) Dispatch(id string, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.entries {
		e := &m.entries[i]
		if id != "" && e.id == id && e.phase == reserved {
			if !e.deadline.IsZero() && !now.Before(e.deadline) {
				return false
			}
			if !e.observationExpires.IsZero() && (now.Before(e.reservedAt) || now.After(e.observationExpires)) {
				return false
			}
			e.phase = dispatched
			return true
		}
	}
	return false
}

// Quarantine retains all reserved units until explicit recovery after drain.
func (m *Manager) Settle(id string, uncertain bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.entries {
		e := &m.entries[i]
		if id != "" && e.id == id && e.phase != quarantined {
			if uncertain {
				e.phase = quarantined
			} else {
				m.remove(i)
			}
			return true
		}
	}
	return false
}
func (m *Manager) remove(i int) {
	for k, n := range m.entries[i].demand {
		m.used[k] -= n
	}
	m.entries[i] = entry{}
}
func (m *Manager) CanRecover() bool { m.mu.Lock(); defer m.mu.Unlock(); return m.canRecover() }
func (m *Manager) canRecover() bool {
	for _, e := range m.entries {
		if e.id != "" && e.phase != quarantined {
			return false
		}
	}
	return true
}
func (m *Manager) AcknowledgeQuarantine() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.canRecover() {
		return false
	}
	for i, e := range m.entries {
		if e.id != "" {
			m.remove(i)
		}
	}
	return true
}

type Dimension struct {
	Name     string `json:"name"`
	Known    bool   `json:"capacity_known"`
	Capacity uint64 `json:"capacity"`
	Reserved uint64 `json:"reserved"`
}
type Lease struct {
	TaskID             string              `json:"task_id"`
	Phase              string              `json:"phase"`
	Deadline           time.Time           `json:"deadline,omitempty"`
	Expired            bool                `json:"deadline_expired"`
	Demand             []Dimension         `json:"demand"`
	GPUVRAM            []DeviceReservation `json:"gpu_vram,omitempty"`
	ObservationExpires time.Time           `json:"observation_expires_at,omitzero"`
}
type Snapshot struct {
	Version             int         `json:"version"`
	Policy              string      `json:"policy"`
	PhysicalEnforcement string      `json:"physical_enforcement"`
	QueueCapacity       int         `json:"queue_capacity"`
	Dimensions          []Dimension `json:"dimensions"`
	Leases              []Lease     `json:"leases"`
}

func (m *Manager) Snapshot(now time.Time) Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := Snapshot{Version: 1, Policy: "atomic_fail_fast_global_recovery", PhysicalEnforcement: "not_qualified", Dimensions: make([]Dimension, 0, count), Leases: []Lease{}}
	for k, l := range m.limits {
		s.Dimensions = append(s.Dimensions, Dimension{names[k], l.Known, l.Capacity, m.used[k]})
	}
	for _, e := range m.entries {
		if e.id == "" {
			continue
		}
		v := Lease{TaskID: e.id, Phase: [3]string{"reserved", "dispatched", "quarantined"}[e.phase], Deadline: e.deadline, Expired: !e.deadline.IsZero() && !now.Before(e.deadline), Demand: []Dimension{}}
		for k, n := range e.demand {
			if n > 0 {
				l := m.limits[k]
				v.Demand = append(v.Demand, Dimension{names[k], l.Known, l.Capacity, n})
			}
		}
		v.GPUVRAM = append([]DeviceReservation(nil), e.devices...)
		v.ObservationExpires = e.observationExpires
		s.Leases = append(s.Leases, v)
	}
	return s
}
