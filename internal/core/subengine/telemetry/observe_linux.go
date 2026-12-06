package telemetry

import (
	"bufio"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"syscall"
)

func readBounded(path string) string {
	f, e := os.Open(path)
	if e != nil {
		return ""
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 65537))
	if e != nil || len(b) > 65536 {
		return ""
	}
	return string(b)
}
func cpuCounters(line string) (uint64, uint64, bool) {
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0, false
	}
	var a [8]uint64
	for i := 0; i < len(a) && i+1 < len(f); i++ {
		v, e := strconv.ParseUint(f[i+1], 10, 64)
		if e != nil {
			return 0, 0, false
		}
		a[i] = v
	}
	var sum uint64
	for _, v := range a {
		if v > math.MaxUint64-sum {
			return 0, 0, false
		}
		sum += v
	}
	return sum, a[3] + a[4], sum > 0
}
func kibField(text, key string) *uint64 {
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) == 3 && f[0] == key && f[2] == "kB" {
			v, e := strconv.ParseUint(f[1], 10, 64)
			if e == nil && v <= math.MaxUint64/1024 {
				v *= 1024
				return &v
			}
			return nil
		}
	}
	return nil
}
func readOS() raw {
	var r raw
	if f, e := os.Open("/proc/stat"); e == nil {
		line, e := bufio.NewReaderSize(f, 4096).ReadSlice('\n')
		if e == nil {
			r.total, r.idle, r.cpuOK = cpuCounters(string(line))
		}
		f.Close()
	}
	r.ram = readHostMemory()
	status := readBounded("/proc/self/status")
	r.rss = kibField(status, "VmRSS:")
	r.metrics.PeakRSS = kibField(status, "VmHWM:")
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) == nil {
		n := u.Utime.Nano() + u.Stime.Nano()
		if n >= 0 {
			v := uint64(n)
			r.process = &v
		}
	}
	return r
}

func readHostMemory() *Memory {
	mem := readBounded("/proc/meminfo")
	total, avail := kibField(mem, "MemTotal:"), kibField(mem, "MemAvailable:")
	if total != nil && avail != nil && *total > 0 && *avail <= *total {
		return &Memory{*total, *avail}
	}
	return nil
}
