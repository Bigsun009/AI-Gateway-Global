package toolchain

import (
	"aigateway/internal/toolpolicy"
	"context"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"
)

// Windows-only native smoke: the test process becomes a deterministic child.
func TestJobChild(t *testing.T) {
	switch os.Getenv("GATEWAY_JOB_TEST") {
	case "output":
		fmt.Print(strings.Repeat("x", outputLimit*4))
		os.Exit(0)
	case "descendant":
		exe, err := os.Executable()
		if err != nil {
			os.Exit(3)
		}
		child := exec.Command(exe, "-test.run=^TestJobChild$")
		child.Env = []string{"SystemRoot=" + os.Getenv("SystemRoot"), "GATEWAY_JOB_TEST=hold"}
		if err := child.Start(); err != nil {
			os.Exit(4)
		}
		if err := child.Process.Release(); err != nil {
			os.Exit(5)
		}
		os.Exit(0)
	case "hold":
		time.Sleep(time.Minute)
		os.Exit(0)
	}
}
func TestJobOutputAndCancel(t *testing.T) {
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	root := os.Getenv("SystemRoot")
	if root == "" {
		t.Skip("SystemRoot missing")
	}
	for _, mode := range []string{"output", "hold"} {
		t.Run(mode, func(t *testing.T) {
			env := append(Environment(filepath.Dir(exe), dir, root), "GATEWAY_JOB_TEST="+mode)
			d := 15 * time.Second
			if mode == "hold" {
				d = 500 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(context.Background(), d)
			defer cancel()
			r := run(ctx, Probe{"native job test", filepath.Base(exe), []string{"-test.run=^TestJobChild$"}}, filepath.Dir(exe), dir, env)
			if mode == "output" {
				if r.Error != "" || r.ExitCode != 0 || !r.Truncated || len(r.Output) != outputLimit {
					t.Fatal(r.Error, r.ExitCode, r.Truncated, len(r.Output))
				}
			} else if !strings.Contains(r.Error, "deadline") {
				t.Fatal(r)
			}
		})
	}
}

// Native Windows only. The runner must drain its owned descendants even if the
// original process exits first; compiling this test is not a runtime pass.
func TestJobDescendantDrain(t *testing.T) {
	if unsafe.Sizeof(jobAccounting{}) != 48 {
		t.Fatal("wrong accounting ABI")
	}
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	root := os.Getenv("SystemRoot")
	if root == "" {
		t.Skip("SystemRoot missing")
	}
	dir := t.TempDir()
	env := append(Environment(filepath.Dir(exe), dir, root), "GATEWAY_JOB_TEST=descendant")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	r := run(ctx, Probe{"native descendant test", filepath.Base(exe), []string{"-test.run=^TestJobChild$"}}, filepath.Dir(exe), dir, env)
	if r.Error != "" || r.ExitCode != 0 {
		t.Fatal(r)
	}
	if r.Job == nil || r.Job.Accounting == nil || r.Job.Accounting.TotalProcesses < 2 {
		t.Fatal("descendant accounting missing", r.Job)
	}
}

// Native Windows only: verify the kernel accepted the configured hard caps.
func TestJobConfiguredLimits(t *testing.T) {
	if unsafe.Sizeof(jobAccountingIO{}) != 96 {
		t.Fatal("incorrect accounting ABI")
	}
	job, e := windows.CreateJobObject(nil, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer windows.CloseHandle(job)
	l := toolpolicy.Limits{CPUPercent: 12, MemoryMiB: 512, Processes: 3}
	if e = configureJob(job, l); e != nil {
		t.Fatal(e)
	}
	var ext windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if e = windows.QueryInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&ext)), uint32(unsafe.Sizeof(ext)), nil); e != nil {
		t.Fatal(e)
	}
	if ext.JobMemoryLimit != uintptr(l.MemoryMiB)<<20 || ext.BasicLimitInformation.ActiveProcessLimit != l.Processes {
		t.Fatal(ext)
	}
	var cpu struct{ Flags, Rate uint32 }
	if e = windows.QueryInformationJobObject(job, windows.JobObjectCpuRateControlInformation, uintptr(unsafe.Pointer(&cpu)), uint32(unsafe.Sizeof(cpu)), nil); e != nil {
		t.Fatal(e)
	}
	if cpu.Flags&5 != 5 || cpu.Rate != l.CPUPercent*100 {
		t.Fatal(cpu)
	}
}
