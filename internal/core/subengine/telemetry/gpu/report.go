// Package gpu provides on-demand, read-only GPU observation. Driver calls run
// in a bootstrap-gated child of the same executable, never inside Core.
package gpu

import (
	"aigateway/internal/agp"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxDevices = 16
const operation = 1

type Memory struct {
	Total uint64 `json:"total_bytes"`
	Used  uint64 `json:"used_bytes"`
	Free  uint64 `json:"free_bytes"`
}
type Device struct {
	Index             uint32  `json:"index"`
	Name              string  `json:"name,omitempty"`
	State             string  `json:"state"`
	BusyPercent       *uint32 `json:"gpu_busy_percent,omitempty"`
	MemoryBusyPercent *uint32 `json:"memory_controller_busy_percent,omitempty"`
	VRAM              *Memory `json:"vram,omitempty"`
}
type Report struct {
	State       string   `json:"state"`
	Source      string   `json:"source"`
	DeviceCount uint32   `json:"driver_device_count,omitempty"`
	Devices     []Device `json:"devices"`
}

func empty(state, source string) Report {
	return Report{State: state, Source: source, Devices: []Device{}}
}
func validName(s string) bool {
	return len(s) <= 128 && utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) == -1
}
func validMemory(m Memory) bool { return m.Total > 0 && m.Used <= m.Total && m.Free <= m.Total-m.Used }
func (r Report) validate() error {
	if r.Source != "nvml_system32" && r.Source != "unsupported_platform" && r.Source != "probe" {
		return fmt.Errorf("invalid gpu source")
	}
	switch r.State {
	case "observed", "partial":
		if r.Source != "nvml_system32" || r.DeviceCount == 0 || len(r.Devices) != int(min(r.DeviceCount, uint32(MaxDevices))) {
			return fmt.Errorf("invalid device count")
		}
	case "no_devices":
		if r.Source != "nvml_system32" || r.DeviceCount != 0 || len(r.Devices) != 0 {
			return fmt.Errorf("invalid empty report")
		}
		return nil
	case "driver_unavailable", "driver_api_unavailable", "init_failed", "enumeration_failed", "cleanup_failed":
		if r.Source != "nvml_system32" {
			return fmt.Errorf("invalid driver status")
		}
		if r.DeviceCount != 0 || len(r.Devices) != 0 {
			return fmt.Errorf("data in failed report")
		}
		return nil
	case "unsupported":
		if r.Source != "unsupported_platform" || r.DeviceCount != 0 || len(r.Devices) != 0 {
			return fmt.Errorf("invalid unsupported report")
		}
		return nil
	default:
		return fmt.Errorf("invalid gpu state")
	}
	complete := r.DeviceCount <= MaxDevices
	for i, d := range r.Devices {
		if d.Index != uint32(i) || !validName(d.Name) {
			return fmt.Errorf("invalid device index or name")
		}
		switch d.State {
		case "observed":
			if d.BusyPercent == nil || d.MemoryBusyPercent == nil || d.VRAM == nil {
				return fmt.Errorf("incomplete device")
			}
		case "partial":
			if d.BusyPercent != nil && d.MemoryBusyPercent != nil && d.VRAM != nil {
				return fmt.Errorf("unexpected partial device")
			}
			complete = false
		case "inaccessible":
			if d.Name != "" || d.BusyPercent != nil || d.MemoryBusyPercent != nil || d.VRAM != nil {
				return fmt.Errorf("inaccessible device with data")
			}
			complete = false
		default:
			return fmt.Errorf("invalid device state")
		}
		if (d.BusyPercent == nil) != (d.MemoryBusyPercent == nil) {
			return fmt.Errorf("incomplete utilization pair")
		}
		if d.BusyPercent != nil && (*d.BusyPercent > 100 || *d.MemoryBusyPercent > 100) {
			return fmt.Errorf("invalid utilization")
		}
		if d.VRAM != nil && !validMemory(*d.VRAM) {
			return fmt.Errorf("invalid memory")
		}
	}
	if (r.State == "observed") != complete {
		return fmt.Errorf("inconsistent completeness")
	}
	return nil
}
func encode(r Report) ([]byte, error) {
	if err := r.validate(); err != nil {
		return nil, err
	}
	var e agp.Encoder
	e.PutU32(1)
	e.PutString(r.State)
	e.PutString(r.Source)
	e.PutU32(r.DeviceCount)
	e.PutU32(uint32(len(r.Devices)))
	for _, d := range r.Devices {
		e.PutU32(d.Index)
		e.PutString(d.Name)
		e.PutString(d.State)
		e.PutBool(d.BusyPercent != nil)
		if d.BusyPercent != nil {
			e.PutU32(*d.BusyPercent)
			e.PutU32(*d.MemoryBusyPercent)
		}
		e.PutBool(d.VRAM != nil)
		if d.VRAM != nil {
			e.PutU64(d.VRAM.Total)
			e.PutU64(d.VRAM.Used)
			e.PutU64(d.VRAM.Free)
		}
	}
	return e.Bytes()
}
func decode(b []byte) (Report, error) {
	d := agp.Decode(b)
	d.Require(d.U32() == 1, "gpu report schema")
	r := Report{State: d.String(40), Source: d.String(32), DeviceCount: d.U32(), Devices: []Device{}}
	for n := d.Count(MaxDevices); n > 0; n-- {
		v := Device{Index: d.U32(), Name: d.String(128), State: d.String(24)}
		if d.Bool() {
			a, b := d.U32(), d.U32()
			v.BusyPercent = &a
			v.MemoryBusyPercent = &b
		}
		if d.Bool() {
			v.VRAM = &Memory{d.U64(), d.U64(), d.U64()}
		}
		r.Devices = append(r.Devices, v)
	}
	if err := d.End(); err != nil {
		return Report{}, err
	}
	return r, r.validate()
}
func clone(r Report) Report {
	r.Devices = append([]Device{}, r.Devices...)
	for i := range r.Devices {
		d := &r.Devices[i]
		if d.BusyPercent != nil {
			x := *d.BusyPercent
			d.BusyPercent = &x
		}
		if d.MemoryBusyPercent != nil {
			x := *d.MemoryBusyPercent
			d.MemoryBusyPercent = &x
		}
		if d.VRAM != nil {
			x := *d.VRAM
			d.VRAM = &x
		}
	}
	return r
}
