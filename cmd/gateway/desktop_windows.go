package main

import (
	"aigateway/internal/desktop"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"syscall"
)

func desktopSupported() bool    { return true }
func desktopRun(v string) error { return desktopSupervisor(v) }
func desktopError(e error) {
	p, err := os.Executable()
	if err == nil {
		b := []byte(e.Error())
		if len(b) > 8192 {
			b = b[:8192]
		}
		_ = os.WriteFile(filepath.Join(filepath.Dir(p), "gateway-startup.log"), b, 0600)
	}
	desktop.Message("Ошибка запуска AI Gateway", e.Error())
}
func attachConsole() {
	// The GUI subsystem does not inherit a console by default. Keep redirected
	// file/pipe handles; attach only for explicit command-line operations.
	k := syscall.NewLazyDLL("kernel32.dll")
	_, _, _ = k.NewProc("AttachConsole").Call(uintptr(0xffffffff))
	if h, e := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE); e == nil && h != 0 && h != windows.InvalidHandle {
		os.Stdout = os.NewFile(uintptr(h), "stdout")
	}
	if h, e := windows.GetStdHandle(windows.STD_ERROR_HANDLE); e == nil && h != 0 && h != windows.InvalidHandle {
		os.Stderr = os.NewFile(uintptr(h), "stderr")
	}
}
