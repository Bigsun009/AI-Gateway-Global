//go:build !windows

package gpu

func observeDriver() Report { return empty("unsupported", "unsupported_platform") }
