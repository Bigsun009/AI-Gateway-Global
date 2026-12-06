// Package toolpolicy defines the operator budget for one diagnostic job.
package toolpolicy

import (
	"fmt"
	"strconv"
	"strings"
)

type Limits struct {
	CPUPercent uint32 `json:"cpu_percent"`
	MemoryMiB  uint32 `json:"memory_mib"`
	Processes  uint32 `json:"processes"`
}

func Default() Limits { return Limits{25, 2048, 8} }
func (l Limits) Validate() error {
	if l.CPUPercent < 1 || l.CPUPercent > 25 || l.MemoryMiB < 128 || l.MemoryMiB > 2048 || l.Processes < 1 || l.Processes > 8 {
		return fmt.Errorf("tool_limits: cpu_percent 1..25, memory_mib 128..2048, processes 1..8")
	}
	return nil
}
func Effective(l *Limits) Limits {
	if l == nil {
		return Default()
	}
	return *l
}

// Parse validates the three editable GUI fields without accepting zero or
// silently clamping operator input.
func Parse(cpu, memory, processes string) (Limits, error) {
	var vals [3]uint32
	for i, s := range []string{cpu, memory, processes} {
		v, e := strconv.ParseUint(strings.TrimSpace(s), 10, 32)
		if e != nil {
			return Limits{}, fmt.Errorf("некорректное числовое ограничение инструментария")
		}
		vals[i] = uint32(v)
	}
	l := Limits{vals[0], vals[1], vals[2]}
	return l, l.Validate()
}
