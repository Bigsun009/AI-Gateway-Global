package telemetry

import "testing"

func TestProcParsing(t *testing.T) {
	total, idle, ok := cpuCounters("cpu 1 2 3 4 5 6 7 8 99 100")
	if !ok || total != 36 || idle != 9 {
		t.Fatal(total, idle, ok)
	}
	for _, line := range []string{"cpu 1 2", "cpu -1 2 3 4", "cpu 18446744073709551615 1 1 1", "cpu0 1 2 3 4"} {
		if _, _, ok := cpuCounters(line); ok {
			t.Fatal(line)
		}
	}
	if v := kibField("MemTotal: 10 kB\n", "MemTotal:"); v == nil || *v != 10240 {
		t.Fatal(v)
	}
	for _, line := range []string{"MemTotal: 18446744073709551615 kB", "MemTotal: 10 MB", "MemTotal: -2 kB"} {
		if kibField(line, "MemTotal:") != nil {
			t.Fatal(line)
		}
	}
}
