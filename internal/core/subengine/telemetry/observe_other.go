//go:build !linux && !windows

package telemetry

func readOS() raw { return raw{} }

func readHostMemory() *Memory { return nil }
