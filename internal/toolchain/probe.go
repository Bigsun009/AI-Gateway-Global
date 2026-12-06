package toolchain

import (
	"aigateway/internal/toolpolicy"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

type Probe struct {
	Name string   `json:"name"`
	Path string   `json:"path"`
	Args []string `json:"args"`
}

var probes = []Probe{{"Go", "ucrt64/bin/go.exe", []string{"version"}}, {"Rust", "ucrt64/bin/rustc.exe", []string{"--version"}}, {"Cargo", "ucrt64/bin/cargo.exe", []string{"--version"}}, {"GCC", "ucrt64/bin/gcc.exe", []string{"--version"}}, {"C++", "ucrt64/bin/g++.exe", []string{"--version"}}, {"Git", "usr/bin/git.exe", []string{"--version"}}, {"CMake", "ucrt64/bin/cmake.exe", []string{"--version"}}, {"Ninja", "ucrt64/bin/ninja.exe", []string{"--version"}}, {"Tesseract", "ucrt64/bin/tesseract.exe", []string{"--version"}}, {"Poppler", "ucrt64/bin/pdftotext.exe", []string{"-v"}}}

type buildCase struct {
	name, file, source, compiler, output string
	args                                 []string
}

var builds = []buildCase{
	{"Go", "main.go", "package main\nimport \"fmt\"\nfunc main(){fmt.Println(42)}\n", "ucrt64/bin/go.exe", "go-smoke.exe", []string{"build", "-trimpath", "-o", "go-smoke.exe", "main.go"}},
	{"Rust", "main.rs", "fn main(){println!(\"42\");}\n", "ucrt64/bin/rustc.exe", "rust-smoke.exe", []string{"main.rs", "-o", "rust-smoke.exe"}},
	{"C", "main.c", "#include <stdio.h>\nint main(void){puts(\"42\");return 0;}\n", "ucrt64/bin/gcc.exe", "c-smoke.exe", []string{"main.c", "-o", "c-smoke.exe"}},
	{"C++", "main.cpp", "#include <iostream>\nint main(){std::cout << 42 << std::endl;return 0;}\n", "ucrt64/bin/g++.exe", "cpp-smoke.exe", []string{"main.cpp", "-o", "cpp-smoke.exe"}},
}

type Result struct {
	Name      string      `json:"name"`
	ExitCode  uint32      `json:"exit_code"`
	Output    string      `json:"output,omitempty"`
	Error     string      `json:"error,omitempty"`
	Truncated bool        `json:"truncated"`
	Job       *JobMetrics `json:"job,omitempty"`
}

// JobMetrics is sampled from the owned Windows job, not inferred from output.
// A missing subrecord means unavailable. I/O includes non-disk I/O.
type JobMetrics struct {
	Accounting             *JobUsage `json:"accounting,omitempty"`
	PeakProcessMemoryBytes *uint64   `json:"peak_process_memory_bytes,omitempty"`
	PeakJobMemoryBytes     *uint64   `json:"peak_job_memory_bytes,omitempty"`
}
type JobUsage struct {
	CPUTime100ns             uint64 `json:"cpu_time_100ns"`
	TotalProcesses           uint32 `json:"total_processes"`
	LimitTerminatedProcesses uint32 `json:"limit_terminated_processes"`
	ReadBytes                uint64 `json:"read_transfer_bytes"`
	WriteBytes               uint64 `json:"write_transfer_bytes"`
	OtherBytes               uint64 `json:"other_transfer_bytes"`
}
type SmokeReport struct {
	RequestedLimits *toolpolicy.Limits `json:"requested_limits,omitempty"`
	Passed          bool               `json:"passed"`
	FilesVerified   int                `json:"files_verified"`
	Results         []Result           `json:"results"`
	Issue           string             `json:"issue,omitempty"`
}

// Environment constructs a closed process environment, not a network sandbox.
func Environment(root, work, systemRoot string) []string {
	p := func(s string) string { return filepath.Join(root, filepath.FromSlash(s)) }
	w := func(s string) string { return filepath.Join(work, s) }
	env := []string{"SystemRoot=" + systemRoot, "WINDIR=" + systemRoot, "PATH=" + strings.Join([]string{p("ucrt64/bin"), p("usr/bin"), filepath.Join(systemRoot, "System32"), systemRoot}, ";"), "COMSPEC=" + filepath.Join(systemRoot, "System32", "cmd.exe"), "HOME=" + work, "USERPROFILE=" + work, "APPDATA=" + w("appdata"), "LOCALAPPDATA=" + w("localappdata"), "TEMP=" + w("temp"), "TMP=" + w("temp"), "GOROOT=" + p("ucrt64/lib/go"), "GOCACHE=" + w("gocache"), "GOMODCACHE=" + w("gomodcache"), "GOPATH=" + w("gopath"), "GOENV=off", "GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off", "GOWORK=off", "CGO_ENABLED=0", "GOMAXPROCS=2", "CARGO_HOME=" + w("cargo"), "CARGO_NET_OFFLINE=true", "CARGO_BUILD_JOBS=2", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + w("gitconfig"), "GIT_TERMINAL_PROMPT=0", "MSYSTEM=UCRT64", "MSYS2_PATH_TYPE=strict", "CHERE_INVOKING=1", "TESSDATA_PREFIX=" + p("ucrt64/share/tessdata")}
	sort.Slice(env, func(i, j int) bool { return strings.ToUpper(env[i]) < strings.ToUpper(env[j]) })
	return env
}
func Smoke(ctx context.Context, root, workParent string, progress func(done, total int, name string)) SmokeReport {
	return SmokeWithLimits(ctx, root, workParent, toolpolicy.Default(), progress)
}
func SmokeWithLimits(ctx context.Context, root, workParent string, limits toolpolicy.Limits, progress func(done, total int, name string)) SmokeReport {
	report := SmokeReport{Results: []Result{}}
	if e := limits.Validate(); e != nil {
		report.Issue = e.Error()
		return report
	}
	report.RequestedLimits = &limits
	if !supported() {
		report.Issue = "real tool execution requires Windows"
		return report
	}
	if progress != nil {
		progress(0, len(probes)+len(builds)*2+1, "Проверка контрольных сумм")
	}
	m, e := Verify(ctx, root)
	if e != nil {
		report.Issue = e.Error()
		return report
	}
	report.FilesVerified = len(m.Files)
	root, e = rootPath(root)
	if e != nil {
		report.Issue = e.Error()
		return report
	}
	if !filepath.IsAbs(workParent) {
		report.Issue = "absolute workspace required"
		return report
	}
	if e = os.MkdirAll(workParent, 0700); e != nil {
		report.Issue = e.Error()
		return report
	}
	entries, e := os.ReadDir(workParent)
	if e != nil {
		report.Issue = e.Error()
		return report
	}
	stale := 0
	for _, d := range entries {
		if d.IsDir() && strings.HasPrefix(d.Name(), "smoke-") {
			stale++
		}
	}
	if stale >= 3 {
		report.Issue = "too many diagnostic workspaces; inspect gateway-work and remove only obsolete smoke directories manually"
		return report
	}
	work, e := os.MkdirTemp(workParent, "smoke-")
	if e != nil {
		report.Issue = e.Error()
		return report
	}
	retain := false
	defer func() {
		if !retain {
			_ = os.RemoveAll(work)
		}
	}()
	for _, d := range []string{"temp", "appdata", "localappdata"} {
		if e = os.Mkdir(filepath.Join(work, d), 0700); e != nil {
			report.Issue = e.Error()
			return report
		}
	}
	systemRoot := os.Getenv("SystemRoot")
	if !filepath.IsAbs(systemRoot) {
		report.Issue = "SystemRoot unavailable"
		return report
	}
	env := Environment(root, work, systemRoot)
	// Once execution starts, retain the owned workspace on ambiguous return or panic.
	retain = true
	retain = runChecks(ctx, root, work, env, limits, progress, &report, runWithLimits)
	if retain {
		report.Issue += "; сохранён каталог gateway-work/" + filepath.Base(work)
	}
	return report
}

// runChecks is the one sequential diagnostic execution path. Any runner error
// is conservatively ambiguous under SmokeChecked's existing contract, so do not
// dispatch a second job before Core has received the terminal report.
func runChecks(ctx context.Context, root, work string, env []string, limits toolpolicy.Limits, progress func(int, int, string), report *SmokeReport, execute func(context.Context, Probe, string, string, []string, toolpolicy.Limits) Result) bool {
	ambiguous := func(r Result) bool { report.Passed = false; report.Issue = r.Name + ": " + r.Error; return true }
	report.Passed = true
	// One isolated job at a time; refuse to run compiler tests if version probes fail.
	total := len(probes) + len(builds)*2 + 1
	for i, p := range probes {
		if ctx.Err() != nil {
			report.Passed = false
			report.Issue = ctx.Err().Error()
			break
		}
		if progress != nil {
			progress(i+1, total, p.Name)
		}
		runCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		r := execute(runCtx, p, root, work, env, limits)
		cancel()
		report.Results = append(report.Results, r)
		if r.Error != "" {
			return ambiguous(r)
		}
		if r.ExitCode != 0 {
			report.Passed = false
		}
	}
	if report.Passed {
		for i, b := range builds {
			if ctx.Err() != nil {
				report.Passed = false
				report.Issue = ctx.Err().Error()
				break
			}
			if e := os.WriteFile(filepath.Join(work, b.file), []byte(b.source), 0600); e != nil {
				report.Passed = false
				report.Issue = e.Error()
				break
			}
			if progress != nil {
				progress(len(probes)+1+i*2, total, "Сборка "+b.name)
			}
			runCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
			res := execute(runCtx, Probe{b.name + " / сборка", b.compiler, slices.Clone(b.args)}, root, work, env, limits)
			cancel()
			report.Results = append(report.Results, res)
			if res.Error != "" {
				return ambiguous(res)
			}
			if res.ExitCode != 0 {
				report.Passed = false
				continue
			}
			if progress != nil {
				progress(len(probes)+2+i*2, total, "Запуск "+b.name)
			}
			runCtx, cancel = context.WithTimeout(ctx, 10*time.Second)
			res = execute(runCtx, Probe{b.name + " / запуск", b.output, nil}, work, work, env, limits)
			cancel()
			if res.Error == "" && res.ExitCode == 0 && strings.TrimSpace(res.Output) != "42" {
				res.Error = "unexpected test output (expected 42)"
			}
			report.Results = append(report.Results, res)
			if res.Error != "" {
				return ambiguous(res)
			}
			if res.ExitCode != 0 {
				report.Passed = false
			}
		}
	} else if report.Issue == "" {
		report.Issue = "version probes failed; compile tests not started"
	}
	if ctx.Err() != nil {
		report.Passed = false
		report.Issue = ctx.Err().Error()
	}
	if progress != nil && report.Passed {
		progress(total, total, "Завершено")
	}

	return false
}

const outputLimit = 16 << 10

type boundedOutput struct {
	data      []byte
	truncated bool
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	n := len(p)
	keep := min(n, outputLimit-len(b.data))
	b.data = append(b.data, p[:keep]...)
	b.truncated = b.truncated || keep < n
	return n, nil
}
func errorResult(p Probe, e error) Result { return Result{Name: p.Name, Error: fmt.Sprint(e)} }
