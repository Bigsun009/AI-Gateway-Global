package toolchain

import (
	"aigateway/internal/toolpolicy"
	"context"
	"fmt"
	"golang.org/x/sys/windows"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"
)

func supported() bool { return true }
func run(ctx context.Context, p Probe, root, work string, env []string) Result {
	return runWithLimits(ctx, p, root, work, env, toolpolicy.Default())
}
func runWithLimits(ctx context.Context, p Probe, root, work string, env []string, limits toolpolicy.Limits) Result {
	if e := limits.Validate(); e != nil {
		return errorResult(p, e)
	}
	if e := ctx.Err(); e != nil {
		return errorResult(p, e)
	}
	job, e := windows.CreateJobObject(nil, nil)
	if e != nil {
		return errorResult(p, e)
	}
	defer windows.CloseHandle(job)
	if e = configureJob(job, limits); e != nil {
		return errorResult(p, e)
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), InheritHandle: 1}
	var read, write windows.Handle
	if e = windows.CreatePipe(&read, &write, &sa, 0); e != nil {
		return errorResult(p, e)
	}
	defer func() {
		if write != 0 {
			windows.CloseHandle(write)
		}
	}()
	defer windows.CloseHandle(read)
	if e = windows.SetHandleInformation(read, windows.HANDLE_FLAG_INHERIT, 0); e != nil {
		return errorResult(p, e)
	}
	nul, _ := windows.UTF16PtrFromString("NUL")
	input, e := windows.CreateFile(nul, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, &sa, windows.OPEN_EXISTING, 0, 0)
	if e != nil {
		return errorResult(p, e)
	}
	defer windows.CloseHandle(input)
	attrs, e := windows.NewProcThreadAttributeList(1)
	if e != nil {
		return errorResult(p, e)
	}
	defer attrs.Delete()
	handles := []windows.Handle{input, write}
	if e = attrs.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), uintptr(len(handles))*unsafe.Sizeof(handles[0])); e != nil {
		return errorResult(p, e)
	}
	target := filepath.Join(root, filepath.FromSlash(p.Path))
	exe, e := windows.UTF16PtrFromString(target)
	if e != nil {
		return errorResult(p, e)
	}
	line, e := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{target}, p.Args...)))
	if e != nil {
		return errorResult(p, e)
	}
	dir, e := windows.UTF16PtrFromString(work)
	if e != nil {
		return errorResult(p, e)
	}
	block := utf16.Encode([]rune(strings.Join(env, "\x00") + "\x00\x00"))
	var pi windows.ProcessInformation
	si := windows.StartupInfoEx{StartupInfo: windows.StartupInfo{Cb: uint32(unsafe.Sizeof(windows.StartupInfoEx{})), Flags: windows.STARTF_USESTDHANDLES, StdInput: input, StdOutput: write, StdErr: write}, ProcThreadAttributeList: attrs.List()}
	e = windows.CreateProcess(exe, line, nil, nil, true, windows.CREATE_SUSPENDED|windows.CREATE_NO_WINDOW|windows.CREATE_UNICODE_ENVIRONMENT|windows.EXTENDED_STARTUPINFO_PRESENT, &block[0], dir, &si.StartupInfo, &pi)
	runtime.KeepAlive(handles)
	if e != nil {
		return errorResult(p, e)
	}
	defer func() {
		if pi.Process != 0 {
			_ = windows.CloseHandle(pi.Process)
		}
		if pi.Thread != 0 {
			_ = windows.CloseHandle(pi.Thread)
		}
	}()
	// The child cannot execute or spawn descendants until job assignment succeeds.
	if e = windows.AssignProcessToJobObject(job, pi.Process); e != nil {
		_ = windows.TerminateProcess(pi.Process, 1)
		_, _ = windows.WaitForSingleObject(pi.Process, 5000)
		return errorResult(p, e)
	}
	if e = ctx.Err(); e != nil {
		_ = windows.TerminateJobObject(job, 1)
		return errorResult(p, e)
	}
	if _, e = windows.ResumeThread(pi.Thread); e != nil {
		_ = windows.TerminateJobObject(job, 1)
		return errorResult(p, e)
	}
	windows.CloseHandle(write)
	write = 0
	var out boundedOutput
	r := Result{Name: p.Name}
	for {
		if e = ctx.Err(); e != nil {
			r.Error = e.Error()
			break
		}
		if _, e = drainPipe(read, &out); e != nil {
			r.Error = e.Error()
			break
		}
		ev, err := windows.WaitForSingleObject(pi.Process, 25)
		if err != nil {
			r.Error = err.Error()
			break
		}
		if ev == windows.WAIT_OBJECT_0 {
			if e = windows.GetExitCodeProcess(pi.Process, &r.ExitCode); e != nil {
				r.Error = e.Error()
			}
			break
		}
		if ev != uint32(windows.WAIT_TIMEOUT) {
			r.Error = fmt.Sprintf("unexpected wait status %d", ev)
			break
		}
	}
	// Descendants are never allowed to remain running after the probe.
	if e = windows.TerminateJobObject(job, 1); e != nil && r.Error == "" {
		r.Error = e.Error()
	}
	ev, waitErr := windows.WaitForSingleObject(pi.Process, 5000)
	if (waitErr != nil || ev != windows.WAIT_OBJECT_0) && r.Error == "" {
		r.Error = "tool process exit not confirmed"
	}
	// Drop our handles before accounting: Windows may retain terminated
	// processes in ActiveProcesses until outstanding references are released.
	if e = windows.CloseHandle(pi.Thread); e == nil {
		pi.Thread = 0
	} else if r.Error == "" {
		r.Error = e.Error()
	}
	if e = windows.CloseHandle(pi.Process); e == nil {
		pi.Process = 0
	} else if r.Error == "" {
		r.Error = e.Error()
	}
	if e = waitJobEmpty(job, 2*time.Second); e != nil {
		if r.Error == "" {
			r.Error = e.Error()
		}
	} else {
		r.Job = observeJob(job)
	}
	// Poll the pipe rather than blocking on a reader goroutine. Bound final drain.
	end := time.Now().Add(2 * time.Second)
	closedNormally := false
	for time.Now().Before(end) {
		closed, err := drainPipe(read, &out)
		if err != nil {
			if r.Error == "" {
				r.Error = err.Error()
			}
			break
		}
		if closed {
			closedNormally = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if !closedNormally && r.Error == "" {
		r.Error = "output pipe did not close normally"
		out.truncated = true
	}
	r.Output = strings.ToValidUTF8(string(out.data), "�")
	r.Truncated = out.truncated
	return r
}

var peek = windows.NewLazySystemDLL("kernel32.dll").NewProc("PeekNamedPipe")

// Read only bytes known to be available, up to 64 KiB per iteration; stdout
// flooding cannot postpone cancellation or grow retained memory.
func drainPipe(h windows.Handle, out *boundedOutput) (bool, error) {
	var buf [8192]byte
	budget := 64 << 10
	for budget > 0 {
		var available uint32
		r, _, err := peek.Call(uintptr(h), 0, 0, 0, uintptr(unsafe.Pointer(&available)), 0)
		if r == 0 {
			if err == windows.ERROR_BROKEN_PIPE || err == windows.ERROR_NO_DATA {
				return true, nil
			}
			return false, err
		}
		if available == 0 {
			return false, nil
		}
		n := min(int(available), len(buf), budget)
		var got uint32
		if e := windows.ReadFile(h, buf[:n], &got, nil); e != nil {
			if e == windows.ERROR_BROKEN_PIPE {
				return true, nil
			}
			return false, e
		}
		if got == 0 {
			return false, nil
		}
		out.Write(buf[:got])
		budget -= int(got)
	}
	return false, nil
}

// Win32 JOBOBJECT_BASIC_ACCOUNTING_INFORMATION, fixed 48-byte ABI.
// This is an observation of the owned job only, not a sandbox guarantee.
type jobAccounting struct {
	UserTime, KernelTime, PeriodUserTime, PeriodKernelTime           int64
	PageFaults, TotalProcesses, ActiveProcesses, TerminatedProcesses uint32
}

func waitJobEmpty(job windows.Handle, timeout time.Duration) error {
	end := time.Now().Add(timeout)
	for {
		var a jobAccounting
		if e := windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&a)), uint32(unsafe.Sizeof(a)), nil); e != nil {
			return fmt.Errorf("job accounting unavailable: %w", e)
		}
		if a.ActiveProcesses == 0 {
			return nil
		}
		if !time.Now().Before(end) {
			return fmt.Errorf("job still contains active processes")
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// JOBOBJECT_BASIC_AND_IO_ACCOUNTING_INFORMATION (96 bytes on x64).
type jobAccountingIO struct {
	Basic jobAccounting
	IO    windows.IO_COUNTERS
}

func observeJob(job windows.Handle) *JobMetrics {
	var m JobMetrics
	var a jobAccountingIO
	if e := windows.QueryInformationJobObject(job, windows.JobObjectBasicAndIoAccountingInformation, uintptr(unsafe.Pointer(&a)), uint32(unsafe.Sizeof(a)), nil); e == nil {
		b := a.Basic
		m.Accounting = checkedJobUsage(b.UserTime, b.KernelTime, b.TotalProcesses, b.ActiveProcesses, b.TerminatedProcesses, a.IO.ReadTransferCount, a.IO.WriteTransferCount, a.IO.OtherTransferCount)
	}
	var ext windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if e := windows.QueryInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&ext)), uint32(unsafe.Sizeof(ext)), nil); e == nil {
		p, j := uint64(ext.PeakProcessMemoryUsed), uint64(ext.PeakJobMemoryUsed)
		// Zero after process exit is not evidence that no memory was used.
		if p != 0 {
			m.PeakProcessMemoryBytes = &p
		}
		if j != 0 {
			m.PeakJobMemoryBytes = &j
		}
	}
	if m.Accounting == nil && m.PeakProcessMemoryBytes == nil && m.PeakJobMemoryBytes == nil {
		return nil
	}
	return &m
}

func configureJob(job windows.Handle, limits toolpolicy.Limits) error {
	if e := limits.Validate(); e != nil {
		return e
	}
	lim := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	lim.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS | windows.JOB_OBJECT_LIMIT_JOB_MEMORY
	lim.BasicLimitInformation.ActiveProcessLimit = limits.Processes
	lim.JobMemoryLimit = uintptr(limits.MemoryMiB) << 20
	if _, e := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&lim)), uint32(unsafe.Sizeof(lim))); e != nil {
		return e
	}
	// Limit the diagnostic job to the requested percentage of total CPU.
	cpu := struct{ Flags, Rate uint32 }{1 | 4, limits.CPUPercent * 100}
	if _, e := windows.SetInformationJobObject(job, windows.JobObjectCpuRateControlInformation, uintptr(unsafe.Pointer(&cpu)), uint32(unsafe.Sizeof(cpu))); e != nil {
		return e
	}
	return nil
}
