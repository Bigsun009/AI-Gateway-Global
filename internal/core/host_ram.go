package core

import (
	"errors"
	"time"
)

var ErrHostRAM = errors.New("недостаточно доступной RAM или показания RAM недоступны")

type hostRAMCheck struct {
	FloorMiB       uint32    `json:"floor_mib"`
	State          string    `json:"state"`
	AvailableBytes uint64    `json:"available_bytes"`
	Observed       bool      `json:"observed"`
	CheckedAt      time.Time `json:"checked_at"`
}

// Check is intentionally not an allocation guarantee. External providers do not
// expose qualified memory demands. No OS I/O under Core.mu/transitionMu.
func (c *Core) checkHostRAM() error {
	floor := c.cfg.HostRAMFloorMiB
	if floor == 0 {
		return nil
	}
	v := hostRAMCheck{FloorMiB: floor, State: "unknown"}
	if c.hostMemory != nil {
		if m := c.hostMemory(); m != nil && m.Total > 0 && m.Available <= m.Total {
			v.Observed = true
			v.AvailableBytes = m.Available
			v.State = "insufficient"
			if m.Available >= uint64(floor)*1024*1024 {
				v.State = "allowed"
			}
		}
	}
	v.CheckedAt = time.Now().UTC()
	c.mu.Lock()
	c.hostGuard = v
	c.mu.Unlock()
	if v.State != "allowed" {
		return ErrHostRAM
	}
	return nil
}
