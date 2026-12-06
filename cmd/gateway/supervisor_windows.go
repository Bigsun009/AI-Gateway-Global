package main

import (
	"aigateway/internal/desktop"
	"aigateway/internal/desktopctl"
	"context"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"os/signal"
	"path/filepath"
	"time"
)

func guiChild(version string) error {
	c, err := desktopctl.Connect(os.Stdin)
	if err != nil {
		return err
	}
	defer c.Close()
	return desktop.Run(version, c)
}
func desktopSupervisor(version string) error {
	// A named event carries only an activation signal; all state/commands are AGP.
	// Lifetime of this non-inheritable mutex handle excludes a second desktop Core.
	ev, err := windows.CreateEvent(nil, 0, 0, windows.StringToUTF16Ptr(`Local\AI.Gateway.Core.Activate.v1`))
	if err != nil && err != windows.ERROR_ALREADY_EXISTS {
		return err
	}
	if ev == 0 {
		return fmt.Errorf("activation event unavailable")
	}
	defer windows.CloseHandle(ev)
	lock, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr(`Local\AI.Gateway.Core.Owner.v1`))
	if err == windows.ERROR_ALREADY_EXISTS {
		if lock != 0 {
			windows.CloseHandle(lock)
		}
		return windows.SetEvent(ev)
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(lock)
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}
	owner := desktopctl.NewOwner(filepath.Join(filepath.Dir(exe), "gateway.cfg"))
	owner.Show = func() bool { v, e := windows.WaitForSingleObject(ev, 0); return e == nil && v == windows.WAIT_OBJECT_0 }
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	defer owner.Shutdown()
	owner.AutoStart()
	failures := 0
	for ctx.Err() == nil {
		started := time.Now()
		exit, err := owner.RunGeneration(ctx, exe)
		if exit {
			return nil
		}
		if ctx.Err() != nil {
			return nil
		}
		if time.Since(started) > time.Minute {
			failures = 0
		}
		failures++
		msg := fmt.Sprintf("GUI завершился без команды выхода (попытка %d): %v. Core продолжает работу.", failures, err)
		_ = os.WriteFile(filepath.Join(filepath.Dir(exe), "gateway-startup.log"), []byte(msg), 0600)
		if failures >= 3 {
			// Do not spin or stop active inference. A repeated EXE launch re-arms GUI.
			for ctx.Err() == nil {
				v, e := windows.WaitForSingleObject(ev, 1000)
				if e != nil {
					return e
				}
				if v == windows.WAIT_OBJECT_0 {
					failures = 0
					_ = windows.SetEvent(ev)
					break
				}
			}
		} else {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(time.Duration(failures) * time.Second):
			}
		}
	}
	return nil
}
