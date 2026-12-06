package desktop

import (
	"aigateway/internal/core"
	"aigateway/internal/modelinspect"
	"aigateway/internal/modelregistry"
	"aigateway/internal/service"
	"context"
	"fmt"
	"github.com/myparsleycat/fairy"
	"golang.org/x/sys/windows"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

type localModelView struct {
	confirmIdle                                         bool
	confirmRuntimeProbe                                 string
	contextTokens                                       string
	directory                                           modelinspect.DirectoryCatalog
	catalog                                             service.ModelCatalog
	notice, path                                        string
	selected                                            map[string]bool
	plan                                                *core.ModelPlan
	page                                                int
	registryPage                                        int
	runtimes                                            service.RuntimeCatalog
	runtimePath, runtimeFamily, runtimeID, matchModelID string
	match                                               *service.RuntimeMatch
}

func (a *desktop) chooseModelDirectory() {
	title, _ := windows.UTF16PtrFromString("Select model catalog")
	var display [windows.MAX_PATH]uint16
	info := folderBrowseInfo{owner: a.window.HWND(), displayName: &display[0], title: title, flags: 0x0001 | 0x0040}
	pidl, _, _ := browseForFolder.Call(uintptr(unsafe.Pointer(&info)))
	if pidl == 0 {
		return
	}
	defer coTaskMemFree.Call(pidl)
	var path [32768]uint16
	ok, _, _ := folderPath.Call(pidl, uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)), 0)
	if ok == 0 {
		a.localModels.notice = "Enter an absolute directory path."
		a.refresh()
		return
	}
	a.localModels.path = windows.UTF16ToString(path[:])
	a.scanModels(a.localModels.path)
}
func (a *desktop) localModelTask(work func(context.Context, chan struct{}) func()) {
	if a.working || a.quitting || a.devkitLocationBusy || a.toolCancel != nil || a.snapshot.Running || !a.configOK || (a.hasConfig && a.edited) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	done := make(chan struct{})
	a.toolCancel = cancel
	a.toolDone = done
	a.working = true
	a.localModels.notice = "Working…"
	a.refresh()
	go func() {
		defer close(done)
		apply := work(ctx, done)
		cancel()
		fairy.Go(func() {
			a.working = false
			a.toolCancel = nil
			a.toolDone = nil
			if !a.quitting {
				apply()
				a.refresh()
			}
		})
	}()
}
func (a *desktop) scanModels(path string) {
	a.localModelTask(func(ctx context.Context, _ chan struct{}) func() {
		r, e := a.client.ModelDirectory(ctx, path)
		if e != nil {
			return func() { a.localModels.notice = e.Error() }
		}
		c, e := a.client.LocalModels()
		var rt service.RuntimeCatalog
		if e == nil {
			rt, e = a.client.LocalRuntimes()
		}
		return func() {
			v := &a.localModels
			v.directory = r
			v.path = r.Root
			v.page = 0
			v.plan = nil
			if e != nil {
				v.notice = e.Error()
				return
			}
			v.catalog = c
			v.runtimes = rt
			v.confirmRuntimeProbe = ""
			v.registryPage = 0
			v.match = nil
			v.notice = fmt.Sprintf("Found: %d; objects checked: %d; skipped: %d", len(r.Candidates), r.Visited, r.Skipped)
			if r.Truncated {
				v.notice += " · scan limit reached"
			}
		}
	})
}
func (a *desktop) registerLocal(path string) {
	a.localModelTask(func(ctx context.Context, done chan struct{}) func() {
		r, e := a.client.RegisterLocalModel(ctx, path, a.localProgress(ctx, done))
		if e != nil {
			return func() { a.localModels.notice = e.Error() }
		}
		c, e := a.client.LocalModels()
		return func() {
			a.localModels.plan = nil
			if e != nil {
				a.localModels.notice = e.Error()
				return
			}
			a.localModels.catalog = c
			a.localModels.match = nil
			a.localModels.notice = "Identified: " + r.Summary.Family + " · " + r.Summary.RuntimeCandidate
		}
	})
}
func (a *desktop) planLocal() {
	tokens, e := strconv.ParseUint(strings.TrimSpace(a.localModels.contextTokens), 10, 64)
	if e != nil || tokens == 0 || tokens > 1048576 {
		a.localModels.notice = "Specify a context of 1–1048576 tokens."
		a.refresh()
		return
	}
	ids := []string{}
	for _, e := range a.localModels.catalog.Catalog.Models {
		if a.localModels.selected[e.ID] {
			ids = append(ids, e.ID)
		}
	}
	a.localModelTask(func(_ context.Context, _ chan struct{}) func() {
		p, e := a.client.LocalModelPlan(ids, tokens)
		return func() {
			if e != nil {
				a.localModels.notice = e.Error()
				return
			}
			a.localModels.plan = &p
			a.localModels.notice = "Budget and preliminary plan calculated; loading not authorized."
		}
	})
}
func (a *desktop) localModelPanel() *fairy.El {
	v := &a.localModels
	if v.contextTokens == "" {
		v.contextTokens = "4096"
	}
	edit := !a.working && !a.devkitLocationBusy && a.toolCancel == nil && !a.snapshot.Running && a.configOK && (!a.hasConfig || !a.edited)
	nodes := []*fairy.El{text("Local model catalog").Weight(600), small("Select a folder. Scanning reads only names and sizes; identification is separate, without extracting .omodel or running models. Stop the API first. On first launch, confirm there are no unfinished tasks; no external provider is required."), themedInput(v.path, func(s string) {
		if edit {
			v.path = s
		}
	}).Key("local-model-directory").Pad(8).Border(1, border).WFull().Disabled(!edit), fairy.Row(btn("Select folder…", edit, a.chooseModelDirectory), btn("Connect", edit && v.path != "", func() { a.scanModels(v.path) }), btn("Refresh saved catalog", edit, func() { a.scanModels("") })).Gap(7).Wrap(), small(v.notice)}
	nodes = append(nodes, btn("Confirm no active tasks…", edit, func() { v.confirmIdle = true }))
	if v.confirmIdle {
		nodes = append(nodes, small("Confirm only if all previous external tasks and execution processes have actually finished. This is the normal Core admission recovery procedure."), fairy.Row(btn("Confirm completion", edit, func() { v.confirmIdle = false; a.confirmLocalIdle() }), btn("Cancel", true, func() { v.confirmIdle = false })).Gap(6).Wrap())
	}

	if a.toolCancel != nil && a.working {
		nodes = append(nodes, btn("Cancel", true, func() { a.toolCancel() }))
	}
	if v.directory.Root != "" {
		nodes = append(nodes, small(v.directory.Root))
		start := min(v.page*16, len(v.directory.Candidates))
		end := min(start+16, len(v.directory.Candidates))
		for _, c := range v.directory.Candidates[start:end] {
			p := c.Path
			nodes = append(nodes, small(p), fairy.Row(small(fmt.Sprintf("%s · %.2f GiB", c.Format, float64(c.Size)/(1<<30))).Grow(1), btn("Identify", edit && (c.Format == ".gguf" || c.Format == ".omodel"), func() { a.registerLocal(p) })).Gap(5).Wrap())
		}
		nodes = append(nodes, fairy.Row(btn("Back", v.page > 0, func() { v.page-- }), small(fmt.Sprintf("%d–%d of %d", start, end, len(v.directory.Candidates))), btn("Next", end < len(v.directory.Candidates), func() { v.page++ })).Gap(7).Wrap())
	}
	nodes = append(nodes, text("Registered models · set plan").Weight(600), small("Historical information; recheck and qualify the runtime before loading."))
	if v.selected == nil {
		v.selected = map[string]bool{}
	}
	start := min(v.registryPage*12, len(v.catalog.Catalog.Models))
	end := min(start+12, len(v.catalog.Catalog.Models))
	for _, e := range v.catalog.Catalog.Models[start:end] {
		id := e.ID
		s := e.Summary
		c := s.Composition
		label := "Select"
		if v.selected[id] {
			label = "Exclude"
		}
		name := s.Family
		if name == "" {
			name = e.Path
		}
		var flags []string
		if c.Projector {
			flags = append(flags, "mmproj")
		}
		if c.Vision {
			flags = append(flags, "vision")
		}
		if c.Audio {
			flags = append(flags, "audio")
		}
		if c.IntegratedMTP {
			flags = append(flags, "built-in MTP")
		}
		if c.ExternalMTP {
			flags = append(flags, "external MTP")
		}
		if c.Draft {
			flags = append(flags, "draft")
		}
		if c.Embedding {
			flags = append(flags, "embedding")
		}
		if c.Reranker {
			flags = append(flags, "reranker")
		}
		if c.Speculative != "" {
			flags = append(flags, c.Speculative)
		}
		if len(flags) == 0 {
			flags = append(flags, "no additional indicators detected")
		}
		matchLabel := "For matching"
		if v.matchModelID == id {
			matchLabel = "Model selected"
		}
		nodes = append(nodes, text(name).Weight(500), small(e.Path), small(fmt.Sprintf("%s · %.2f GiB · %d components · %s", s.RuntimeCandidate, float64(e.Fingerprint.Size)/(1<<30), c.Components, c.Roles)), small(strings.Join(flags, " · ")), fairy.Row(btn(label, edit, func() { v.selected[id] = !v.selected[id]; v.plan = nil }), btn(matchLabel, edit, func() { v.matchModelID = id; v.match = nil })).Gap(6).Wrap())
		if v := s.Variants; v.Mode != "" {
			if v.Mode == "single_set" {
				nodes = append(nodes, small(fmt.Sprintf("Package: single set, payload %.2f GiB", float64(v.MaxPayloadBytes)/(1<<30))))
			} else {
				nodes = append(nodes, small(fmt.Sprintf("Package: %d alternative sets; %.2f–%.2f GiB of data; common parts %.2f GiB", v.Count, float64(v.MinPayloadBytes)/(1<<30), float64(v.MaxPayloadBytes)/(1<<30), float64(v.SharedBytes)/(1<<30))), small("Candidate order: "+v.Order+" (selection only after trial execution)"))
			}
			if v.HintIssue {
				nodes = append(nodes, small("Some primary.variant hints were not recognized; order requires verification."))
			}
			if v.Truncated {
				nodes = append(nodes, small("Candidate order shown partially."))
			}
		}
		if c.Components == 0 || e.ParserRevision != modelregistry.ParserRevision {
			nodes = append(nodes, small("Old record: re-identify the file for current contents and plan."), btn("Re-identify", edit, func() { a.registerLocal(e.Path) }))
		}
	}
	nodes = append(nodes, fairy.Row(btn("Back", v.registryPage > 0, func() { v.registryPage-- }), small(fmt.Sprintf("%d–%d of %d", start, end, len(v.catalog.Catalog.Models))), btn("Next", end < len(v.catalog.Catalog.Models), func() { v.registryPage++ })).Gap(7).Wrap(), small("Context for KV estimate (tokens, F16)"), themedInput(v.contextTokens, func(s string) {
		if edit {
			v.contextTokens = s
			v.plan = nil
		}
	}).Key("local-context-tokens").Pad(8).Border(1, border).WFull().Disabled(!edit), btn("Estimate selected set", edit && len(v.catalog.Catalog.Models) > 0, a.planLocal))
	if p := v.plan; p != nil {
		ref := map[string]string{"unknown": "Available RAM not measured.", "stored_bytes_within_ram": "File sizes fit available RAM after reserve (not an admission decision).", "stored_bytes_exceed_ram": "File sizes exceed available RAM after reserve."}[p.RAMReference]
		nodes = append(nodes, small(ref))
		nodes = append(nodes, small(fmt.Sprintf("Models: %d · file size: %.2f GiB · available RAM: %.2f GiB · RAM reserve: %.2f GiB", p.Count, float64(p.StoredBytes)/(1<<30), float64(p.RAMAvailable)/(1<<30), float64(p.RAMReserve)/(1<<30))), small(fmt.Sprintf("KV F16 at %d tokens: %.2f GiB (unknown for %d models). Main: %d; embedding: %d; reranker: %d; other: %d.", p.ContextTokens, float64(p.KVBytesKnown)/(1<<30), p.KVUnknownModels, p.RoleCounts.Main, p.RoleCounts.Embedding, p.RoleCounts.Reranker, p.RoleCounts.Other)), small("Combined file sizes and partial KV estimates do not predict RAM/VRAM usage. Buffers, placement, package variants and actual consumption require runtime qualification."))
		if b := p.Budget; b != nil {
			gib := func(n uint64) float64 { return float64(n) / (1 << 30) }
			nodes = append(nodes, text("Separate memory budgets · OS snapshot").Weight(600))
			if b.RAM.Known {
				nodes = append(nodes, small(fmt.Sprintf("RAM: free %.2f GiB; manual reserve %.2f; peak headroom %.2f; estimated budget %.2f GiB", gib(b.RAM.Free), gib(b.RAM.Reserve), gib(b.RAM.Headroom), gib(b.RAM.Available))))
			} else {
				nodes = append(nodes, small("RAM: no reliable observations"))
			}
			if len(b.GPUs) == 0 {
				nodes = append(nodes, small("VRAM: no measured pools ("+b.GPUState+")"))
			}
			for _, g := range b.GPUs {
				if g.Memory.Known {
					nodes = append(nodes, small(fmt.Sprintf("GPU %d · %s: free %.2f GiB; headroom %.2f; budget %.2f GiB", g.Index, g.Name, gib(g.Memory.Free), gib(g.Memory.Headroom), gib(g.Memory.Available))))
				} else {
					nodes = append(nodes, small(fmt.Sprintf("GPU %d · %s: VRAM not measured", g.Index, g.Name)))
				}
			}
		}
		if p.Residency != nil {
			nodes = append(nodes, small(fmt.Sprintf("Actual residency plan: no measured profiles for %d models. Loading not authorized.", len(p.Residency.Blocked))))
		}
		if q := p.CPUReference; q != nil {
			switch q.State {
			case "fits_together", "fits_in_waves":
				nodes = append(nodes, small(fmt.Sprintf("Indicative CPU plan (file + F16 KV): %d waves. Excludes working buffers; not a prediction or authorization.", len(q.Waves))))
				for i, w := range q.Waves {
					nodes = append(nodes, small(fmt.Sprintf("Wave %d: %d models, %.2f GiB (indicative)", i+1, len(w.Models), float64(w.RAM)/(1<<30))))
				}
			case "profiles_missing":
				nodes = append(nodes, small(fmt.Sprintf("Indicative CPU plan unavailable: insufficient metadata or complex contents for %d models.", len(q.Blocked))))
			case "ram_unknown":
				nodes = append(nodes, small("Indicative CPU plan: RAM not measured."))
			case "no_fitting_profile":
				nodes = append(nodes, small("Indicative CPU plan: a model does not fit even in this scenario. Actual GPU placement has not been evaluated."))
			}
		}
	}
	nodes = append(nodes, a.localRuntimePanel(edit))
	return panel(nodes...)
}

var builderRuntimes = []string{"llama.cpp", "stable-diffusion.cpp", "onnxruntime", "pytorch", "audio.cpp", "moss-tts.cpp", "nemo-speech.cpp"}

func (a *desktop) localRuntimePanel(edit bool) *fairy.El {
	v := &a.localModels
	if v.runtimeFamily == "" {
		v.runtimeFamily = builderRuntimes[0]
	}
	nodes := []*fairy.El{text("Local runtimes").Weight(600), small("Choose a family and enter the full path to a native executable component. Header and SHA-256 checks do not execute it or qualify inference.")}
	row := []*fairy.El{}
	for _, name := range builderRuntimes {
		label := name
		if name == v.runtimeFamily {
			label = "✓ " + name
		}
		row = append(row, btn(label, edit, func() { v.runtimeFamily = name }))
	}
	nodes = append(nodes, fairy.Row(row...).Gap(5).Wrap(), themedInput(v.runtimePath, func(s string) {
		if edit {
			v.runtimePath = s
		}
	}).Key("local-runtime-path").Pad(8).Border(1, border).WFull().Disabled(!edit), btn("Register runtime", edit && v.runtimePath != "", a.registerLocalRuntime), btn("Refresh runtime list", edit, a.refreshLocalRuntimes))
	for _, r := range v.runtimes.Catalog.Runtimes {
		id := r.ID
		label := "Select"
		if v.runtimeID == id {
			label = "Selected"
		}
		nodes = append(nodes, small(r.Family+" · "+r.Platform), small(r.Path), btn(label, edit, func() { v.runtimeID = id; v.match = nil; v.confirmRuntimeProbe = "" }))
		if v.runtimeID == id && r.Family == "llama.cpp" && r.Platform == "windows/amd64" {
			if ev := r.VersionProbe; ev.Revision != "" {
				status := map[string]string{"version_reported": "Version reported by the runtime", "version_unrecognized": "Version format unrecognized", "exit_failed": "Nonzero exit code", "output_truncated": "Output truncated"}[ev.Status]
				nodes = append(nodes, small(fmt.Sprintf("Historical probe: %s · %s · exit %d · %d ms · %s", status, ev.ReportedVersion, ev.ExitCode, ev.DurationMS, ev.ObservedAt.Local().Format("2006-01-02 15:04:05"))))
				if ev.PeakJobCommitBytes > 0 {
					nodes = append(nodes, small(fmt.Sprintf("Peak job commit: %.1f MiB (not model memory)", float64(ev.PeakJobCommitBytes)/(1<<20))))
				}
			}
			nodes = append(nodes, btn("Probe startup and version…", edit, func() { v.confirmRuntimeProbe = id }))
			if v.confirmRuntimeProbe == id {
				nodes = append(nodes, small("The selected EXE will run with --version. Confirm only a trusted EXE and all its DLLs. A Job Object limits CPU, memory and process count, but does not limit VRAM or isolate the filesystem or network. No model path is passed."), small("SHA-256: "+r.Fingerprint.SHA256), fairy.Row(btn("Trust and run probe", edit, func() { v.confirmRuntimeProbe = ""; a.probeLocalRuntimeVersion(id, r.Fingerprint.SHA256) }), btn("Cancel", true, func() { v.confirmRuntimeProbe = "" })).Gap(6).Wrap())
			}
		}
	}
	nodes = append(nodes, btn("Match model and runtime", edit && v.runtimeID != "" && v.matchModelID != "", a.matchLocalRuntime))
	if m := v.match; m != nil {
		msg := map[string]string{"candidate_match_unqualified": "Families match. Actual loading was not tested.", "declared_family_mismatch": "Families do not match.", "model_content_changed": "Model contents changed.", "model_parser_changed": "Re-identification required.", "runtime_content_changed": "Runtime contents changed.", "unknown_candidate": "Model family unknown."}[m.Status]
		if msg == "" {
			msg = m.Status
		}
		nodes = append(nodes, small(msg), small("Execution not authorized."))
		if p := m.ProbePreflight; p != nil {
			states := map[string]string{"unsupported_pair": "Requires GGUF / llama-cli.exe (Windows x64)", "unsupported_metadata": "Insufficient metadata or composite model", "invalid_limits": "Invalid diagnostic job limits", "version_probe_required": "Successful version probe required", "ram_unknown": "RAM observation unavailable", "reference_exceeds_job_budget": "Reference exceeds diagnostic job budget", "insufficient_ram_for_job_budget": "Available RAM is below the job limit", "reference_fits_unqualified": "Reference fits; inference remains unqualified"}
			status := states[p.Status]
			if status == "" {
				status = p.Status
			}
			nodes = append(nodes, text("CPU probe preflight").Weight(600), small(status))
			if p.ReferenceBytes > 0 {
				nodes = append(nodes, small(fmt.Sprintf("Context %d · file %.1f MiB · KV F16 %.1f MiB · reference %.1f MiB", p.ContextTokens, float64(p.FileBytes)/(1<<20), float64(p.KVReferenceBytes)/(1<<20), float64(p.ReferenceBytes)/(1<<20))))
				if p.RAM.Known {
					nodes = append(nodes, small(fmt.Sprintf("RAM budget %.1f MiB", float64(p.RAM.Available)/(1<<20))))
				} else {
					nodes = append(nodes, small("RAM budget: no data"))
				}
				if p.JobCommitLimitBytes > 0 {
					nodes = append(nodes, small(fmt.Sprintf("Job commit limit %.1f MiB", float64(p.JobCommitLimitBytes)/(1<<20))))
				}
			}
			nodes = append(nodes, small("Excludes working buffers and overhead; not a measurement, authorization or launch."))
		}
	}
	return fairy.Col(nodes...).Gap(8).WFull()
}
func (a *desktop) refreshLocalRuntimes() {
	a.localModelTask(func(_ context.Context, _ chan struct{}) func() {
		r, e := a.client.LocalRuntimes()
		return func() {
			if e != nil {
				a.localModels.notice = e.Error()
				return
			}
			a.localModels.runtimes = r
			a.localModels.confirmRuntimeProbe = ""
			a.localModels.notice = "Runtime catalog refreshed."
		}
	})
}
func (a *desktop) registerLocalRuntime() {
	p, f := a.localModels.runtimePath, a.localModels.runtimeFamily
	a.localModelTask(func(ctx context.Context, done chan struct{}) func() {
		r, e := a.client.RegisterLocalRuntime(ctx, p, f, a.localProgress(ctx, done))
		if e != nil {
			return func() { a.localModels.notice = e.Error() }
		}
		list, e := a.client.LocalRuntimes()
		return func() {
			if e != nil {
				a.localModels.notice = e.Error()
				return
			}
			a.localModels.runtimes = list
			a.localModels.runtimeID = r.ID
			a.localModels.confirmRuntimeProbe = ""
			a.localModels.match = nil
			a.localModels.notice = "Runtime registered; not executed."
		}
	})
}
func (a *desktop) probeLocalRuntimeVersion(id, expectedSHA string) {
	a.localModelTask(func(ctx context.Context, done chan struct{}) func() {
		ev, err := a.client.ProbeLocalRuntimeVersion(ctx, id, expectedSHA, true, a.localProgress(ctx, done))
		if err != nil {
			return func() { a.localModels.notice = err.Error() }
		}
		list, err := a.client.LocalRuntimes()
		return func() {
			if err != nil {
				a.localModels.notice = err.Error()
				return
			}
			a.localModels.runtimes = list
			a.localModels.notice = "Probe finished; inference is not qualified. " + ev.ReportedVersion
			a.localModels.match = nil
		}
	})
}
func (a *desktop) matchLocalRuntime() {
	m, r := a.localModels.matchModelID, a.localModels.runtimeID
	a.localModelTask(func(ctx context.Context, done chan struct{}) func() {
		v, e := a.client.MatchLocalRuntime(ctx, m, r, a.localProgress(ctx, done))
		return func() {
			if e != nil {
				a.localModels.notice = e.Error()
				return
			}
			a.localModels.match = &v
			a.localModels.notice = "Matching complete."
		}
	})
}
func (a *desktop) localProgress(ctx context.Context, done chan struct{}) func(int, int, string) {
	return func(n, t int, phase string) {
		fairy.GoQuiet(func() {
			if a.toolDone == done && ctx.Err() == nil {
				if phase == "runtime_version" {
					a.localModels.notice = "Running the runtime version probe…"
					a.refresh()
					return
				}
				labels := map[string]string{"registry_initial": "Initial model SHA-256", "registry_final": "Final model SHA-256", "registry_verify": "Checking model SHA-256", "container_initial": "Initial container check", "container_final": "Final container check", "payload_hash": "Checking components", "runtime_initial": "Initial runtime SHA-256", "runtime_final": "Final runtime SHA-256"}
				label := labels[phase]
				if label == "" {
					label = phase
				}
				a.localModels.notice = fmt.Sprintf("%s: %d%%", label, n)
				a.refresh()
			}
		})
	}
}

func (a *desktop) confirmLocalIdle() {
	a.localModelTask(func(_ context.Context, _ chan struct{}) func() {
		e := a.client.ConfirmOfflineModelIdle()
		return func() {
			if e != nil {
				a.localModels.notice = e.Error()
				return
			}
			a.localModels.notice = "Admission restored. Connect or refresh the catalog."
		}
	})
}
