package gpu

import (
	"bytes"
	"golang.org/x/sys/windows"
	"unsafe"
)

// Only the DCH driver's system-directory NVML is accepted. No PATH lookup,
// no app-local DLL, no installation and no fallback to executable searches.
func observeDriver() Report {
	const source = "nvml_system32"
	dll := windows.NewLazySystemDLL("nvml.dll")
	if dll.Load() != nil {
		return empty("driver_unavailable", source)
	}
	init, shutdown := dll.NewProc("nvmlInit_v2"), dll.NewProc("nvmlShutdown")
	count, handle := dll.NewProc("nvmlDeviceGetCount_v2"), dll.NewProc("nvmlDeviceGetHandleByIndex_v2")
	for _, p := range []*windows.LazyProc{init, shutdown, count, handle} {
		if p.Find() != nil {
			return empty("driver_api_unavailable", source)
		}
	}
	mem, util, name := dll.NewProc("nvmlDeviceGetMemoryInfo"), dll.NewProc("nvmlDeviceGetUtilizationRates"), dll.NewProc("nvmlDeviceGetName")
	memOK, utilOK, nameOK := mem.Find() == nil, util.Find() == nil, name.Find() == nil
	if rc, _, _ := init.Call(); uint32(rc) != 0 {
		return empty("init_failed", source)
	}
	result := func() Report {
		var n uint32
		if rc, _, _ := count.Call(uintptr(unsafe.Pointer(&n))); uint32(rc) != 0 {
			return empty("enumeration_failed", source)
		}
		if n == 0 {
			return empty("no_devices", source)
		}
		r := empty("observed", source)
		r.DeviceCount = n
		if n > MaxDevices {
			r.State = "partial"
		}
		for i := uint32(0); i < min(n, MaxDevices); i++ {
			d := Device{Index: i, State: "inaccessible"}
			var h uintptr
			if rc, _, _ := handle.Call(uintptr(i), uintptr(unsafe.Pointer(&h))); uint32(rc) != 0 || h == 0 {
				r.State = "partial"
				r.Devices = append(r.Devices, d)
				continue
			}
			d.State = "observed"
			if nameOK {
				var buf [128]byte
				if rc, _, _ := name.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))); uint32(rc) == 0 {
					if end := bytes.IndexByte(buf[:], 0); end >= 0 && validName(string(buf[:end])) {
						d.Name = string(buf[:end])
					}
				}
			}
			if utilOK {
				var u struct{ GPU, Memory uint32 }
				if rc, _, _ := util.Call(h, uintptr(unsafe.Pointer(&u))); uint32(rc) == 0 && u.GPU <= 100 && u.Memory <= 100 {
					d.BusyPercent = &u.GPU
					d.MemoryBusyPercent = &u.Memory
				}
			}
			// nvmlMemory_t v1 is ordered total, free, used (all unsigned long long).
			if memOK {
				var m struct{ Total, Free, Used uint64 }
				if rc, _, _ := mem.Call(h, uintptr(unsafe.Pointer(&m))); uint32(rc) == 0 {
					v := Memory{Total: m.Total, Free: m.Free, Used: m.Used}
					if validMemory(v) {
						d.VRAM = &v
					}
				}
			}
			if d.VRAM == nil || d.BusyPercent == nil {
				d.State = "partial"
				r.State = "partial"
			}
			r.Devices = append(r.Devices, d)
		}
		return r
	}()
	if rc, _, _ := shutdown.Call(); uint32(rc) != 0 {
		return empty("cleanup_failed", source)
	}
	return result
}
