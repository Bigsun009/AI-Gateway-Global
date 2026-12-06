package guts

import "golang.org/x/sys/cpu"

// x/sys checks OS support for vector register state, not just CPUID bits.
var (
	haveAVX2   = cpu.X86.HasAVX2
	haveAVX512 = cpu.X86.HasAVX512F && cpu.X86.HasAVX512BW && cpu.X86.HasAVX512VL
)
