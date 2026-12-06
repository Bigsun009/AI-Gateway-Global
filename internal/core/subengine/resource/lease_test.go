package resource

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestEveryDimensionAtomic(t *testing.T) {
	now := time.Now()
	for k := Kind(0); k < count; k++ {
		t.Run(names[k], func(t *testing.T) {
			var l Limits
			for i := range l {
				l[i] = Limit{true, 2}
			}
			m := New(l)
			var a, b Budget
			a[k] = 2
			b[k] = 1
			b[(k+1)%count] = 1
			if e := m.Reserve("a", now.Add(time.Hour), now, a); e != nil {
				t.Fatal(e)
			}
			if e := m.Reserve("b", time.Time{}, now, b); !errors.Is(e, ErrCapacity) {
				t.Fatal(e)
			}
			s := m.Snapshot(now)
			if len(s.Leases) != 1 || s.Dimensions[(k+1)%count].Reserved != 0 {
				t.Fatal(s)
			}
			if !m.Settle("a", false) || m.Settle("a", false) {
				t.Fatal("release")
			}
			if e := m.Reserve("b", time.Time{}, now, b); e != nil {
				t.Fatal(e)
			}
		})
	}
}
func TestUnknownAndOverflow(t *testing.T) {
	var l Limits
	l[RAMBytes] = Limit{true, math.MaxUint64}
	m := New(l)
	now := time.Now()
	var b Budget
	b[CPUThreads] = 1
	if !errors.Is(m.Reserve("a", time.Time{}, now, b), ErrCapacity) {
		t.Fatal("unknown accepted")
	}
	b = Budget{}
	b[RAMBytes] = math.MaxUint64
	if e := m.Reserve("a", time.Time{}, now, b); e != nil {
		t.Fatal(e)
	}
	b[RAMBytes] = 1
	if !errors.Is(m.Reserve("b", time.Time{}, now, b), ErrCapacity) {
		t.Fatal("overflow accepted")
	}
	if m.Snapshot(now).Dimensions[RAMBytes].Reserved != math.MaxUint64 {
		t.Fatal("overflow")
	}
}
func TestExpiryQuarantineAndRecovery(t *testing.T) {
	m := New(LegacyLimits())
	now := time.Now()
	var b Budget
	b[Model] = 1
	if !errors.Is(m.Reserve("old", now, now, b), ErrExpired) {
		t.Fatal("expired admitted")
	}
	if e := m.Reserve("a", now.Add(time.Second), now, b); e != nil {
		t.Fatal(e)
	}
	if !m.Dispatch("a", now) || m.Dispatch("a", now) {
		t.Fatal("dispatch replay")
	}
	if !m.Snapshot(now.Add(time.Hour)).Leases[0].Expired || m.AcknowledgeQuarantine() {
		t.Fatal("expiry released running lease")
	}
	if !m.Settle("a", true) || m.Settle("a", false) {
		t.Fatal("quarantine bypass")
	}
	if !errors.Is(m.Reserve("b", time.Time{}, now, b), ErrCapacity) {
		t.Fatal("quarantine not held")
	}
	if !m.AcknowledgeQuarantine() {
		t.Fatal("ack")
	}
	if e := m.Reserve("b", time.Time{}, now, b); e != nil {
		t.Fatal(e)
	}
	if m.Settle("a", false) || len(m.Snapshot(now).Leases) != 1 {
		t.Fatal("stale release")
	}
}
func TestConcurrentBoundedAdmission(t *testing.T) {
	var l Limits
	l[Model] = Limit{true, 1000}
	m := New(l)
	var b Budget
	b[Model] = 1
	var wg sync.WaitGroup
	var accepted atomic.Int32
	now := time.Now()
	for i := 0; i < 256; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if m.Reserve(fmt.Sprint(i), time.Time{}, now, b) == nil {
				accepted.Add(1)
			}
		}(i)
	}
	wg.Wait()
	s := m.Snapshot(now)
	if accepted.Load() != MaxLeases || len(s.Leases) != MaxLeases || s.Dimensions[Model].Reserved != MaxLeases {
		t.Fatal(accepted.Load(), s)
	}
	for _, v := range s.Leases {
		wg.Add(1)
		go func(id string) { defer wg.Done(); m.Settle(id, false); m.Settle(id, false) }(v.TaskID)
	}
	wg.Wait()
	if len(m.Snapshot(now).Leases) != 0 || m.Snapshot(now).Dimensions[Model].Reserved != 0 {
		t.Fatal("leak")
	}
}
func TestThreeSyntheticContours(t *testing.T) {
	var l Limits
	for _, k := range []Kind{Model, Agent, Build} {
		l[k] = Limit{true, 1}
	}
	l[CPUThreads] = Limit{true, 6}
	l[RAMBytes] = Limit{true, 12}
	m := New(l)
	now := time.Now()
	for i, k := range []Kind{Model, Agent, Build} {
		var b Budget
		b[k] = 1
		b[CPUThreads] = 2
		b[RAMBytes] = 4
		if e := m.Reserve(fmt.Sprint(i), time.Time{}, now, b); e != nil {
			t.Fatal(e)
		}
	}
	s := m.Snapshot(now)
	if len(s.Leases) != 3 || s.Dimensions[CPUThreads].Reserved != 6 || s.Dimensions[RAMBytes].Reserved != 12 {
		t.Fatal(s)
	}
	var b Budget
	b[GPUSlots] = 1
	if !errors.Is(m.Reserve("unknown", time.Time{}, now, b), ErrCapacity) {
		t.Fatal("unqualified GPU")
	}
}
