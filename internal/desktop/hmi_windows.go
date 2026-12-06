package desktop

import (
	"aigateway/internal/config"
	"aigateway/internal/core"
	"aigateway/internal/desktopctl"
	"aigateway/internal/workspace"
	"fmt"
	"github.com/myparsleycat/fairy"
	"github.com/myparsleycat/fairy/layout"
	"strings"
	"time"
)

const pageModels = 8

type navItem struct {
	page  int
	label string
}

var navigation = []navItem{{0, "Overview"}, {6, "Connection"}, {pageModels, "Models and runtimes"}, {4, "AI DevKit"}, {5, "Projects"}, {3, "Components"}, {2, "Diagnostics"}, {1, "Settings"}, {7, "Appearance"}}

func (a *desktop) navigate(page int) {
	a.page = page
	a.showKeys = false
	if page == 5 && !a.projectLoaded && !a.working {
		a.projectAction(workspace.Command{Op: workspace.CatalogView})
	}
	if page == 4 {
		a.checkDevKitLocation("", false)
	}
	a.refresh()
}

// Navigation pictograms are independent of the approved window/tray icon.
// The same logical geometry is used in every palette and at every DPI.
func navIcon(page int, c fairy.Color) *fairy.El {
	return fairy.Canvas(func(p *fairy.Painter) {
		line := func(x, y, x2, y2 float32) { p.Line(x, y, x2, y2, 1.3, c) }
		box := func(x, y, w, h float32) { p.StrokeRect(x, y, w, h, 1.3, 1.2, c) }
		switch page {
		case 0:
			for _, x := range []float32{2, 10} {
				for _, y := range []float32{2, 10} {
					box(x, y, 6, 6)
				}
			}
		case 6:
			p.Arc(5, 5, 3.2, 0, 6.283, 1.3, c)
			p.Arc(13, 13, 3.2, 0, 6.283, 1.3, c)
			line(7, 7, 11, 11)
		case pageModels:
			box(2, 2, 14, 6)
			box(2, 10, 14, 6)
			line(4, 5, 7, 5)
			line(4, 13, 7, 13)
		case 4:
			line(6, 3, 1, 9)
			line(1, 9, 6, 15)
			line(12, 3, 17, 9)
			line(17, 9, 12, 15)
			line(10, 2, 8, 16)
		case 5:
			line(1, 5, 7, 5)
			line(7, 5, 9, 7)
			line(9, 7, 17, 7)
			line(17, 7, 17, 16)
			line(17, 16, 1, 16)
			line(1, 16, 1, 5)
		case 3:
			box(3, 3, 12, 12)
			for _, v := range []float32{5, 9, 13} {
				line(v, 0, v, 3)
				line(v, 15, v, 18)
				line(0, v, 3, v)
				line(15, v, 18, v)
			}
			box(6, 6, 6, 6)
		case 2:
			line(1, 9, 5, 9)
			line(5, 9, 7, 3)
			line(7, 3, 11, 15)
			line(11, 15, 13, 9)
			line(13, 9, 17, 9)
		case 1:
			p.Arc(9, 9, 7, 0, 6.283, 1.3, c)
			p.Arc(9, 9, 2.7, 0, 6.283, 1.3, c)
		case 7:
			p.Arc(9, 9, 7, 0, 6.283, 1.3, c)
			line(9, 2, 9, 16)
			p.Arc(9, 9, 4, 0, 3.1416, 3.5, c)
		}
	}).Size(18, 18).Shrink(0)
}
func (a *desktop) navRow(n navItem) *fairy.El {
	active := a.page == n.page
	mark := fairy.Col().W(3).H(26).Shrink(0)
	col := dim
	if active {
		mark.Fill(accent).Radius(1)
		col = accent
	}
	label := text(n.label).FontSize(13).NoWrap().Ellipsis().Grow(1).MinW(0)
	if active {
		label.Weight(600)
	}
	row := fairy.Row(mark, navIcon(n.page, col), label).H(36).Gap(8).PadEdges(0, 7, 0, 0).Align(layout.AlignCenter).WFull().Radius(4).Role(fairy.RoleButton).Label(n.label).Focusable().OnClick(func() { a.navigate(n.page) }).Tooltip(n.label)
	if active {
		row.Fill(selected).HoverFill(selected)
	} else {
		row.HoverFill(hover)
	}
	if palette.ID != "default" {
		row.FocusRing(2, focus)
	}
	return row.Key(fmt.Sprintf("nav-%d", n.page))
}
func (a *desktop) sidebar() *fairy.El {
	children := []*fairy.El{heading("AI Gateway").FontSize(18), small("Control panel")}
	for _, n := range navigation {
		children = append(children, a.navRow(n))
	}
	return fairy.Col(children...).W(205).Shrink(0).HFull().ScrollY().Pad(12).Gap(5).Fill(surface).BorderEdges(0, 1, 0, 0, border)
}

func primaryBtn(label string, enabled bool, f func()) *fairy.El {
	b := btn(label, enabled, f)
	if enabled {
		fg := fairy.Hex(0xffffff)
		// Use the higher contrast endpoint; never rely on theme brightness alone.
		if contrast(palette.Accent, 0xffffff) < contrast(palette.Accent, 0x161616) {
			fg = fairy.Hex(0x161616)
		}
		b.Fill(accent).Color(fg).Border(1, accent).HoverFill(accent)
	}
	return b
}

func contourCard(name, state, details string, warning bool) *fairy.El {
	c := accent
	if state == "Not checked" || state == "Disabled" || state == "No intermediary" || state == "Not connected" || state == "Checking…" {
		c = dim
	}
	if warning {
		c = alert
	}
	return fairy.Col(small(name).NoWrap().Ellipsis(), fairy.Row(fairy.Canvas(func(p *fairy.Painter) { p.Circle(5, 5, 3, c) }).Size(10, 10).Shrink(0), text(state).Weight(600).FontSize(15).Grow(1).MinW(0)).Gap(6).Align(layout.AlignCenter), small(details)).Pad(11).Gap(7).Fill(paper).Radius(5).Border(1, border).Grow(1).Basis(0).MinW(0)
}

func (a *desktop) catalogStatus(idx int) (string, string, bool) {
	endpoint := a.cfg.Unsloth
	enabled := a.cfg.ModelEnabled()
	if idx == 1 {
		endpoint = a.cfg.Hermes
		enabled = a.cfg.AgentEnabled()
	}
	if !enabled {
		return "Disabled", "Not configured", false
	}
	if a.report == nil || a.catalogIdentities[idx] != catalogIdentity(endpoint.BaseURL, a.keys[endpoint.KeyEnv]) {
		return "Not checked", "API configured", false
	}
	c := a.report.Unsloth
	if idx == 1 {
		c = a.report.Hermes
	}
	at := a.report.Handshake.ObservedAt.Local().Format("15:04:05")
	if !c.Available {
		return "Unavailable", "Check: " + at, true
	}
	if time.Since(a.report.Handshake.ObservedAt) > 60*time.Second {
		return "Catalog stale", "Check: " + at, true
	}
	return "Catalog available", fmt.Sprintf("%d ID · %s", a.modelCounts[idx], at), false
}
func (a *desktop) contourCards() *fairy.El {
	ms, md, mw := a.catalogStatus(0)
	as, ad, aw := a.catalogStatus(1)
	if !a.cfg.AgentEnabled() {
		as = "No intermediary"
		ad = "External agent: API/MCP"
	}
	ds, dd, dw := "Not connected", "Catalog not loaded", false
	if a.devkitLocationBusy {
		ds = "Checking…"
	} else if a.devkitConnection.Issue != "" {
		ds = "Not connected"
		dd = "Check AI DevKit"
		dw = true
	} else if a.devkitConnection.Catalog.Version != "" {
		ds = "Connected"
		dd = fmt.Sprintf("%d components", a.devkitConnection.Catalog.Active)
	}
	return fairy.Row(contourCard("Model Gateway", ms, md, mw), contourCard("Agent Gateway", as, ad, aw), contourCard("SDK & Build", ds, dd, dw)).Gap(9).WFull()
}
func resourceRow(label string, known bool, fraction float64, value string) *fairy.El {
	bar := fairy.Canvas(func(p *fairy.Painter) {
		w, h := p.Size()
		p.RoundRect(0, 0, w, h, 3, surface)
		if known && fraction > 0 {
			p.RoundRect(0, 0, w*float32(min(1, max(0, fraction))), h, 3, accent)
		}
	}).H(9).Grow(1).MinW(0)
	if !known {
		value = "No data"
	}
	return fairy.Row(small(label).W(48).Shrink(0), bar, small(value).W(135).Shrink(0)).Gap(9).Align(layout.AlignCenter).WFull()
}
func memoryRow(label string, total, used uint64) *fairy.El {
	if total == 0 || used > total {
		return resourceRow(label, false, 0, "")
	}
	f := float64(used) / float64(total)
	return resourceRow(label, true, f, fmt.Sprintf("%.0f%% · %.1f/%.1f GiB", f*100, float64(used)/(1<<30), float64(total)/(1<<30)))
}
func (a *desktop) resourcePanel() *fairy.El {
	v := a.snapshot.Dashboard
	g := a.gpuView
	hostAt := "no measurements"
	if !v.ObservedAt.IsZero() {
		hostAt = v.ObservedAt.Local().Format("15:04:05")
	}
	gpuAt := "on demand, NVML"
	if !g.ObservedAt.IsZero() {
		gpuAt = g.ObservedAt.Local().Format("15:04:05") + " · " + gpuStateLabel(g.State)
	}
	if a.gpuNotice != "" {
		gpuAt = a.gpuNotice
	}
	hostFresh := !v.ObservedAt.IsZero() && !v.ObservedAt.After(time.Now()) && time.Since(v.ObservedAt) <= 5*time.Second
	gpuFresh := !g.ObservedAt.IsZero() && !g.ObservedAt.After(time.Now()) && time.Since(g.ObservedAt) <= 30*time.Second
	if !hostFresh {
		v = desktopctl.Dashboard{}
		hostAt += " · stale"
	}
	rows := []*fairy.El{text("Resource usage").Weight(600),
		resourceRow("CPU", v.CPUKnown, float64(v.CPUPermille)/1000, fmt.Sprintf("%.1f%%", float64(v.CPUPermille)/10)), memoryRow("RAM", v.RAMTotal, v.RAMTotal-v.RAMAvailable)}
	if v.MetricsMask&desktopctl.MetricSystemCommit != 0 {
		rows = append(rows, memoryRow("Commit", v.CommitLimit, v.CommitUsed), small(fmt.Sprintf("System commit peak: %.1f GiB · committed virtual memory", float64(v.CommitPeak)/(1<<30))))
	}
	if gpuFresh && g.Count > 0 {
		for i := uint32(0); i < g.Count; i++ {
			d := g.Devices[i]
			name := d.Name
			if name == "" {
				name = fmt.Sprintf("GPU %d", d.Index)
			}
			rows = append(rows, small(name), resourceRow("GPU", d.BusyKnown, float64(d.Busy)/100, fmt.Sprintf("%d%%", d.Busy)), memoryRow("VRAM", d.Total, d.Used))
			var gpuDetails []string
			if d.Total > 0 {
				gpuDetails = append(gpuDetails, fmt.Sprintf("Free VRAM: %.2f GiB", float64(d.Free)/(1<<30)))
			}
			if d.BusyKnown {
				gpuDetails = append(gpuDetails, fmt.Sprintf("Memory controller: %d%%", d.MemoryBusy))
			}
			if len(gpuDetails) > 0 {
				rows = append(rows, small(strings.Join(gpuDetails, " · ")))
			}
		}
		if g.DeviceCount > g.Count {
			rows = append(rows, small(fmt.Sprintf("Showing %d of %d GPUs", g.Count, g.DeviceCount)))
		}
	} else {
		rows = append(rows, resourceRow("GPU", false, 0, ""), memoryRow("VRAM", 0, 0))
		if !g.ObservedAt.IsZero() && !gpuFresh {
			gpuAt += " · stale"
		}
	}
	var details []string
	if v.MetricsMask&desktopctl.MetricRSS != 0 {
		details = append(details, fmt.Sprintf("RAM %.1f MiB", float64(v.RSS)/(1<<20)))
	}
	if v.MetricsMask&desktopctl.MetricPeakRSS != 0 {
		details = append(details, fmt.Sprintf("RAM peak %.1f MiB", float64(v.PeakRSS)/(1<<20)))
	}
	if v.MetricsMask&desktopctl.MetricPrivateCommit != 0 {
		details = append(details, fmt.Sprintf("commit %.1f MiB", float64(v.PrivateCommit)/(1<<20)))
	}
	if v.MetricsMask&desktopctl.MetricPeakCommit != 0 {
		details = append(details, fmt.Sprintf("commit peak %.1f MiB", float64(v.PeakCommit)/(1<<20)))
	}
	if v.MetricsMask&desktopctl.MetricHandles != 0 {
		details = append(details, fmt.Sprintf("handles %d", v.Handles))
	}
	if v.MetricsMask&desktopctl.MetricProcessCPU != 0 {
		details = append(details, fmt.Sprintf("CPU %.1f%%", float64(v.ProcessCPUPermille)/10))
	}
	if len(details) > 0 {
		rows = append(rows, small("Core process (excludes GUI and external backends): "+strings.Join(details, " · ")))
	}
	rows = append(rows, small("CPU / RAM: "+hostAt+" · GPU: "+gpuAt), fairy.Row(btn("Measure GPU / VRAM", !a.working, a.measureGPU), small("OS observations, not execution limits").Grow(1).MinW(0)).Gap(8).Align(layout.AlignCenter).Wrap())
	return panel(rows...)
}
func (a *desktop) measureGPU() {
	if a.working || a.quitting {
		return
	}
	a.working = true
	a.gpuNotice = "Measuring…"
	a.refresh()
	go func() {
		v, err := a.client.GPUView()
		fairy.Go(func() {
			a.working = false
			if err != nil {
				a.gpuView = desktopctl.GPUView{}
				a.gpuNotice = err.Error()
			} else {
				a.gpuView = v
				a.gpuNotice = ""
			}
			a.refresh()
		})
	}()
}

// A dedicated view over the existing controller and draft. It does not
// attach or load native runtimes, or create a second model registry.
func (a *desktop) modelsPage() *fairy.El {
	edit := !a.working && !a.snapshot.Running && a.configOK
	list := []*fairy.El{heading("Models and runtimes"), small("Local catalog and model backend connection. Registration does not mean the model is loaded."), panel(text("Model API").Weight(600), a.field("/v1 address", "models-url", &a.cfg.Unsloth.BaseURL, edit, false), a.secret("Backend key", a.cfg.Unsloth.KeyEnv, edit), a.field("Backend model ID", "models-id", &a.cfg.Unsloth.Model, edit, false), small("Public agent ID: "+config.ChatAlias), btn(map[bool]string{true: "Hide keys", false: "Show keys"}[a.showKeys], true, func() { a.showKeys = !a.showKeys }), fairy.Row(primaryBtn("Check catalog", !a.working, func() { a.inspect(false) }), btn("Save", edit, a.save), btn("Start", !a.working && !a.snapshot.Running && a.hasConfig && !a.edited, a.start)).Gap(7).Wrap()), panel(text("Allowed inference IDs").Weight(600), small("One ID per line. Does not grant access to all models automatically."), themedInput(a.modelList, func(s string) {
		if edit {
			a.modelList = s
			a.edited = true
		}
	}).Key("models-allowed").Multiline().H(78).WFull().Pad(8).Border(1, border).Disabled(!edit))}
	if a.report != nil && a.catalogIdentities[0] == catalogIdentity(a.cfg.Unsloth.BaseURL, a.keys[a.cfg.Unsloth.KeyEnv]) {
		c := a.report.Unsloth
		state, details, _ := a.catalogStatus(0)
		rows := []*fairy.El{text(state).Weight(600), small(details)}
		if c.Issue != "" {
			rows = append(rows, small(c.Issue))
		}
		for _, id := range c.Models {
			id := id
			rows = append(rows, fairy.Row(text(id).FontSize(13).Grow(1).MinW(0), btn("Select", a.canChooseCatalog(0, id, c), func() { a.chooseCatalog(0, id) })).Align(layout.AlignCenter).Gap(8).WFull())
		}
		if n := a.modelCounts[0] - len(c.Models); n > 0 {
			rows = append(rows, small(fmt.Sprintf("%d more IDs; full list via doctor", n)))
		}
		if len(c.Missing) > 0 {
			rows = append(rows, small("Missing: "+strings.Join(c.Missing, ", ")))
		}
		list = append(list, panel(rows...))
	}
	list = append(list, a.localModelPanel())
	list = append(list, panel(text("Runtimes").Weight(600), small("A configured API does not establish model loading or the native runtime in use."), btn("Diagnostics", true, func() { a.navigate(2) }), btn("Agent connection", true, func() { a.navigate(6) })))
	return fairy.Col(list...).Gap(12).WFull()
}

// Keep the existing safety and exit panels in the overview.
func (a *desktop) gatewayState() (string, string) {
	if !a.snapshot.Running {
		return "Stopped", "Configure the backend and start the API."
	}
	var s core.State = a.snapshot.State
	if s.Uncertain {
		return "Admission blocked", "Verify that external tasks have completed."
	}
	if s.UIActive || s.InferenceActive {
		return "Request running", "Execution slot occupied."
	}
	return "API running", "Waiting for requests. Catalogs are checked separately."
}

func gpuStateLabel(state string) string {
	switch state {
	case "observed":
		return "measured"
	case "partial":
		return "partial data"
	case "driver_unavailable", "driver_api_unavailable":
		return "NVML unavailable"
	case "no_devices":
		return "no GPU found"
	case "busy":
		return "measurement busy"
	case "cancelled", "probe_cancelled":
		return "canceled"
	case "probe_exit_unconfirmed":
		return "probe completion unconfirmed"
	case "unsupported":
		return "not supported"
	default:
		return "measurement unavailable"
	}
}
