// Package desktop is the Fairy presentation/controller layer. It does not own
// a second Core or launch another service process.
package desktop

import (
	"aigateway/internal/adapter"
	"aigateway/internal/components"
	"aigateway/internal/config"
	"aigateway/internal/core"
	"aigateway/internal/desktopctl"
	"aigateway/internal/devkit"
	"aigateway/internal/diagnostics"
	"aigateway/internal/toolchain"
	"aigateway/internal/toolpolicy"
	"aigateway/internal/workspace"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"github.com/myparsleycat/fairy"
	"github.com/myparsleycat/fairy/layout"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type desktop struct {
	localModels                                                                                          localModelView
	version, path                                                                                        string
	window                                                                                               *fairy.Window
	windowIcon                                                                                           uintptr
	appearance                                                                                           theme
	gpuView                                                                                              desktopctl.GPUView
	gpuNotice                                                                                            string
	appearanceNotice                                                                                     string
	tray                                                                                                 *tray
	page                                                                                                 int
	cfg                                                                                                  config.Config
	raw                                                                                                  []byte
	keys                                                                                                 map[string]string
	modelList, timeout                                                                                   string
	hostRAMFloor, toolCPU, toolRAM, toolProcesses                                                        string
	hasConfig, configOK, edited, working, quitting, recoverConfirm, exitConfirm, showKeys                bool
	status                                                                                               string
	client                                                                                               *desktopctl.Client
	snapshot                                                                                             desktopctl.Status
	modelCounts                                                                                          [2]int
	catalogIdentities                                                                                    [2][32]byte
	report                                                                                               *core.Inspection
	inventory                                                                                            *diagnostics.Inventory
	runID, runResult                                                                                     string
	appReport                                                                                            *components.Report
	appResult                                                                                            string
	devkitConnection                                                                                     devkit.Connection
	devkitPath, devkitNotice                                                                             string
	devkitLocationBusy, devkitEditPath, devkitShowContents, devkitShowCheck                              bool
	devkitCheck                                                                                          *devkit.CheckReport
	devkitCheckMessage                                                                                   string
	smokeReport                                                                                          *toolchain.SmokeReport
	smokeText                                                                                            string
	toolCancel                                                                                           context.CancelFunc
	toolDone                                                                                             chan struct{}
	projects                                                                                             workspace.Snapshot
	managedRoot, managedRootInput, attachmentPath                                                        string
	projectName, projectPath, projectBrowseID, projectRel, projectPreview, projectMessage, projectRemove string
	projectDirectory                                                                                     *workspace.Directory
	projectLoaded                                                                                        bool
	grantToken                                                                                           string
	grantWriteConfirm                                                                                    bool
}

func randomKey() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(b[:])
}
func defaults() config.Config {
	return config.Config{Version: 2, Listen: "127.0.0.1:8765", UIKeyEnv: "GATEWAY_UI_KEY", InferenceKeyEnv: "GATEWAY_INFER_KEY", Unsloth: config.Endpoint{KeyEnv: "UNSLOTH_API_KEY", Model: config.UnslothMarker}, Hermes: config.Endpoint{KeyEnv: "HERMES_API_KEY"}, InferenceModels: []string{config.UnslothMarker}, TimeoutSeconds: 600}
}
func (a *desktop) keyNames() []string {
	return []string{a.cfg.UIKeyEnv, a.cfg.InferenceKeyEnv, a.cfg.Unsloth.KeyEnv, a.cfg.Hermes.KeyEnv}
}
func (a *desktop) load() {
	if a.working || a.snapshot.Running {
		return
	}
	a.working = true
	a.refresh()
	go func() {
		f, e := a.client.Load()
		fairy.Go(func() { a.working = false; a.applyForm(f, e); a.refresh() })
	}()
}
func (a *desktop) applyForm(f desktopctl.Form, e error) {
	a.cfg = defaults()
	a.setToolDraft(toolpolicy.Default())
	a.keys = map[string]string{}
	a.raw = nil
	a.hasConfig = false
	a.configOK = true
	a.report = nil
	a.inventory = nil
	a.smokeReport = nil
	a.smokeText = ""
	a.edited = false
	a.recoverConfirm = false
	a.showKeys = false
	if e != nil {
		a.configOK = false
		a.status = "Error reading settings: " + e.Error()
		a.page = 1
		return
	}
	if f.Exists {
		a.hasConfig = true
		a.raw = f.Raw
		c, err := config.Decode(f.Raw)
		if err != nil {
			a.configOK = false
			a.status = "Settings not read: " + err.Error()
			a.page = 1
			return
		}
		a.cfg = c
		a.setToolDraft(toolpolicy.Effective(c.ToolLimits))
	}
	for i, k := range a.keyNames() {
		a.keys[k] = f.Keys[i]
		if i < 2 && a.keys[k] == "" {
			a.keys[k] = randomKey()
			a.edited = true
		}
	}
	a.modelList = strings.Join(a.cfg.InferenceModels, "\n")
	a.timeout = strconv.Itoa(a.cfg.TimeoutSeconds)
	a.hostRAMFloor = strconv.FormatUint(uint64(a.cfg.HostRAMFloorMiB), 10)
	if !a.hasConfig {
		a.page = 1
		a.status = "Initial setup. In Models and runtimes, connect a local catalog before configuring the API. Hermes is not required."
	} else if f.KeyIssue != "" {
		a.page = 1
		a.status = "DPAPI keys unavailable. Re-enter the keys and save settings."
	} else {
		a.status = "Settings loaded."
	}
}
func (a *desktop) applyStatus(v desktopctl.Status) {
	if v.Serial < a.snapshot.Serial {
		return
	}
	was := a.snapshot
	a.snapshot = v
	if v.Show {
		a.show()
	}
	if was.Running && !v.Running && !a.working {
		a.status = "Local API stopped."
		if v.Issue != "" {
			a.status += " " + v.Issue
		}
	}
	// Serial and Show are transport metadata, not visual changes.
	was.Serial = v.Serial
	was.Show = v.Show
	if a.page != 0 || (a.window != nil && !a.window.IsVisible()) {
		was.Dashboard = v.Dashboard
	}
	if was != v {
		a.refresh()
	}
}
func (a *desktop) candidate() (config.Runtime, error) {
	if !a.configOK {
		return config.Runtime{}, fmt.Errorf("correct the existing configuration file and reload it")
	}
	c := a.cfg
	c.InferenceModels = nil
	for _, line := range strings.Split(a.modelList, "\n") {
		if s := strings.TrimSpace(line); s != "" {
			c.InferenceModels = append(c.InferenceModels, s)
		}
	}
	n, e := strconv.Atoi(strings.TrimSpace(a.timeout))
	if e != nil {
		return config.Runtime{}, fmt.Errorf("invalid timeout")
	}
	c.TimeoutSeconds = n
	floor, err := strconv.ParseUint(strings.TrimSpace(a.hostRAMFloor), 10, 32)
	if err != nil || floor > config.MaxHostRAMFloorMiB {
		return config.Runtime{}, fmt.Errorf("RAM threshold: 0..1048576 MiB")
	}
	c.HostRAMFloorMiB = uint32(floor)
	limits, err := toolpolicy.Parse(a.toolCPU, a.toolRAM, a.toolProcesses)
	if err != nil {
		return config.Runtime{}, err
	}
	if c.ToolLimits != nil || limits != toolpolicy.Default() {
		c.ToolLimits = &limits
	}
	return config.Validate(c, func(k string) string { return a.keys[k] })
}
func (a *desktop) save() {
	if a.working || a.snapshot.Running {
		return
	}
	r, e := a.candidate()
	if e != nil {
		a.status = "Not saved: " + e.Error()
		a.refresh()
		return
	}
	a.working = true
	a.refresh()
	raw := a.raw
	page := a.page
	go func() {
		e := a.client.Save(r, raw)
		var f desktopctl.Form
		if e == nil {
			f, e = a.client.Load()
		}
		fairy.Go(func() {
			a.working = false
			if e != nil {
				a.status = "Not saved or reloaded: " + e.Error()
			} else {
				a.applyForm(f, nil)
				if a.configOK && !a.edited {
					a.status = "Settings saved. Keys protected by DPAPI."
				}
			}
			if page == pageModels && a.configOK {
				a.page = pageModels
			} else {
				a.page = 1
			}
			a.refresh()
		})
	}()
}
func (a *desktop) start() {
	if a.working || a.snapshot.Running || a.quitting {
		return
	}
	if !a.hasConfig || a.edited {
		a.page = 1
		a.status = "Save settings first."
		a.show()
		return
	}
	if _, e := a.candidate(); e != nil {
		a.status = "Cannot start: " + e.Error()
		a.page = 1
		a.show()
		return
	}
	a.working = true
	a.recoverConfirm = false
	a.showKeys = false
	a.status = "Starting local gateway…"
	a.refresh()
	raw := a.raw
	go func() {
		v, e := a.client.Start(raw)
		fairy.Go(func() {
			a.working = false
			if e != nil {
				a.status = "Failed to start: " + e.Error()
				a.show()
			} else {
				a.applyStatus(v)
				a.status = "Local API started."
				if v.Issue != "" {
					a.status += " " + v.Issue
				}
			}
			a.refresh()
			if e == nil {
				a.discoverApps()
			}
		})
	}()
}
func (a *desktop) stop() {
	if a.working || !a.snapshot.Running {
		return
	}
	a.working = true
	a.recoverConfirm = false
	a.showKeys = false
	a.status = "Closing connections…"
	a.refresh()
	go func() {
		v, e := a.client.Stop()
		if e != nil {
			if status, se := a.client.Status(); se == nil {
				v = status
			}
		}
		fairy.Go(func() {
			a.working = false
			if v.Serial != 0 {
				a.applyStatus(v)
			}
			a.status = "Local API stopped."
			if e != nil {
				a.status = "Stop: " + e.Error()
			}
			a.refresh()
			if a.quitting {
				if !a.snapshot.Running {
					a.quitNow()
				} else {
					a.quitting = false
				}
			}
		})
	}()
}
func (a *desktop) requestExit() {
	if a.working {
		return
	}
	if a.snapshot.Running {
		a.exitConfirm = true
		a.page = 0
		a.show()
		a.refresh()
		return
	}
	a.quitNow()
}
func (a *desktop) quitNow() {
	a.quitting = true
	a.working = true
	a.refresh()
	go func() {
		e := a.client.Exit()
		fairy.Go(func() {
			if e != nil {
				a.status = "Exit: " + e.Error()
			}
			if a.tray != nil {
				a.tray.close()
				a.tray = nil
			}
			fairy.Quit()
		})
	}()
}
func (a *desktop) show() {
	if a.window != nil {
		a.window.Show()
		a.window.Update()
	}
}
func (a *desktop) hide() {
	if a.tray != nil && a.tray.ready {
		a.showKeys = false
		a.projectPreview = ""
		a.grantToken = ""
		a.grantWriteConfirm = false
		a.window.Hide()
	} else {
		a.status = "Tray icon unavailable. Window left open."
		a.refresh()
	}
}
func (a *desktop) refresh() {
	if a.window != nil {
		a.window.Update()
	}
	if a.tray != nil {
		state := "stopped"
		if a.snapshot.Running {
			state = "running"
		}
		if a.working {
			state = "operation"
		}
		if a.snapshot.Running && a.snapshot.State.Uncertain {
			state = "confirmation required"
		}
		a.tray.tip("AI Gateway — " + state)
	}
}
func (a *desktop) inspect(prepare bool) {
	if a.working || a.quitting || prepare && a.snapshot.Running {
		return
	}
	r, e := a.candidate()
	if e != nil {
		a.status = "API check: " + e.Error()
		a.page = 1
		return
	}
	a.working = true
	a.status = "Passive diagnostics…"
	a.refresh()
	go func() {
		view, err := a.client.Inspect(r, prepare)
		fairy.Go(func() {
			a.working = false
			if err != nil {
				a.status = "Diagnostics: " + err.Error()
				a.refresh()
				return
			}
			a.report = &view.Report
			a.catalogIdentities = [2][32]byte{catalogIdentity(r.Unsloth.BaseURL, r.UnslothKey), catalogIdentity(r.Hermes.BaseURL, r.HermesKey)}
			a.modelCounts = view.Counts
			a.inventory = &view.Inventory
			a.status = "Diagnostics complete. Generation and tool execution were not tested."
			if a.page != pageModels && a.page != 0 {
				a.page = 2
			}
			if view.InventoryIssue != "" {
				a.status += " " + view.InventoryIssue
			}
			if prepare {
				if view.Prepared == nil {
					a.status = "Auto-select: " + view.PrepareIssue
				} else {
					a.cfg = *view.Prepared
					a.modelList = strings.Join(a.cfg.InferenceModels, "\n")
					a.edited = true
					a.page = 1
					a.status = "IDs populated. Review and save settings."
				}
			}
			a.refresh()
		})
	}()
}
func (a *desktop) inspectRun() {
	if a.working || !a.snapshot.Running || strings.TrimSpace(a.runID) == "" {
		return
	}
	a.working = true
	id := strings.TrimSpace(a.runID)
	go func() {
		v, e := a.client.InspectRun(id)
		fairy.Go(func() {
			a.working = false
			if e != nil {
				a.runResult = e.Error()
			} else {
				a.runResult = fmt.Sprintf("%+v", v)
			}
			a.refresh()
		})
	}()
}
func (a *desktop) recover() {
	if !a.snapshot.Running || a.working || !a.recoverConfirm {
		return
	}
	a.working = true
	go func() {
		err := a.client.Recover()
		fairy.Go(func() {
			a.working = false
			a.recoverConfirm = false
			if err != nil {
				a.status = "Recovery failed: " + err.Error()
			} else {
				a.status = "Admission restored on your confirmation."
			}
			a.refresh()
		})
	}()
}
func Run(version string, client *desktopctl.Client) error {
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	exe, e = filepath.EvalSymlinks(exe)
	if e != nil {
		return e
	}
	a := &desktop{version: version, path: filepath.Join(filepath.Dir(exe), "gateway.cfg"), client: client}
	f, e := client.Load()
	a.applyForm(f, e)
	v, e := client.Status()
	if e != nil {
		return e
	}
	a.snapshot = v
	if v.Running {
		a.status = "Local API started."
	}
	if v.Issue != "" {
		a.status = v.Issue
	}
	a.appearance, e = loadTheme(filepath.Dir(a.path))
	if e != nil {
		a.appearanceNotice = "Using the default theme: " + e.Error()
	}
	applyPalette(a.appearance)
	icon := themeIconPNG(a.appearance)
	defer func() {
		if a.windowIcon != 0 {
			destroyIcon(a.windowIcon)
		}
		if a.toolCancel != nil {
			a.toolCancel()
		}
		client.Close()
		if a.toolDone != nil {
			<-a.toolDone
		}
	}()
	stopPoll := make(chan struct{})
	defer close(stopPoll)
	return fairy.Main(func() error {
		w, e := fairy.NewWindow(fairy.Options{Title: "AI Gateway · " + version, Width: 1040, Height: 680, MinWidth: 780, MinHeight: 520, Font: "Segoe UI", FontSize: 14, TextColor: ink, Background: fairy.Hex(a.appearance.Background), Dark: a.appearance.Dark, StartHidden: true, View: a.view, OnClose: func() bool { a.hide(); return false }})
		if e != nil {
			return e
		}
		a.window = w
		if !a.setWindowIcon(icon) {
			a.appearanceNotice = "Failed to set the window icon."
		}
		t, e := newTray(icon, a.show, func() {
			a.status = "Explorer: failed to restore the tray icon."
			a.show()
		}, func() []fairy.MenuItem {
			return []fairy.MenuItem{{Label: "Open dashboard", OnClick: a.show}, {Label: "Diagnostics", OnClick: func() { a.page = 2; a.show(); a.inspect(false) }}, {Label: "Start gateway", Disabled: a.working || a.snapshot.Running, OnClick: a.start}, {Label: "Stop gateway", Disabled: a.working || !a.snapshot.Running, OnClick: a.stop}, {Separator: true}, {Label: "Exit", Disabled: a.working, OnClick: a.requestExit}}
		})
		if e != nil {
			a.status = "Tray unavailable: " + e.Error()
			a.show()
		} else {
			a.tray = t
		}
		fairy.OnSessionEnd(func() {
			if a.toolCancel != nil {
				a.toolCancel()
			}
			client.Close()
		})
		// Poll off the UI thread; never wait for IPC while rendering. One bounded
		// request in flight, no accumulation when long diagnostics are running.
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			var pending atomic.Bool
			for {
				select {
				case <-stopPoll:
					return
				case <-ticker.C:
					if !pending.CompareAndSwap(false, true) {
						continue
					}
					v, ok, e := client.Poll()
					if !ok {
						pending.Store(false)
						continue
					}
					if e != nil {
						fairy.GoQuiet(func() {
							if !a.quitting {
								fairy.Quit()
							}
						})
						return
					}
					fairy.GoQuiet(func() {
						defer pending.Store(false)
						if a.window.IsVisible() && a.window.IsMinimized() && a.tray != nil && a.tray.ready {
							a.hide()
						}
						a.applyStatus(v)
					})
				}
			}
		}()
		if !a.snapshot.Running || !a.configOK || a.snapshot.Show || a.snapshot.Issue != "" {
			a.show()
		}
		a.discoverApps()
		a.checkDevKitLocation("", true)
		return nil
	})
}

func text(s string) *fairy.El    { return fairy.Text(s).Color(ink).FontSize(14) }
func small(s string) *fairy.El   { return fairy.Text(s).Color(dim).FontSize(12) }
func heading(s string) *fairy.El { return text(s).FontSize(20).Weight(600) }
func btn(label string, enabled bool, f func()) *fairy.El {
	e := fairy.Text(label).FontSize(13).Weight(550).PadXY(12, 9).Radius(4).Fill(surface).Border(1, border).Role(fairy.RoleButton)
	if enabled {
		e = e.Color(ink).HoverFill(hover).Focusable().OnClick(f)
		if palette.ID != "default" {
			e.FocusRing(2, focus)
		}
		return e
	}
	return e.Color(dim).Disabled(true)
}
func panel(children ...*fairy.El) *fairy.El {
	return fairy.Col(children...).Pad(14).Gap(9).Fill(paper).Radius(6).Border(1, border).WFull()
}
func (a *desktop) field(label, key string, p *string, editable, secret bool) *fairy.El {
	e := themedInput(*p, func(s string) {
		if editable {
			*p = s
			a.edited = true
		}
	}).Key(key).PadXY(10, 8).WFull().Fill(paper).Border(1, border).Radius(4).Disabled(!editable)
	if secret && !a.showKeys {
		e.Password()
	}
	return fairy.Col(small(label), e).Gap(4).WFull()
}
func (a *desktop) secret(label, key string, editable bool) *fairy.El {
	var change func(string)
	if editable {
		change = func(s string) { a.keys[key] = s; a.edited = true }
	}
	e := themedInput(a.keys[key], change).Key("secret-"+key).PadXY(10, 8).WFull().Fill(paper).Border(1, border).Radius(4)
	if !a.showKeys {
		e.Password()
	}
	return fairy.Col(small(label), e).Gap(4).WFull()
}

func (a *desktop) view(cx *fairy.Cx) *fairy.El {
	side := a.sidebar()
	var body *fairy.El
	switch a.page {
	case 1:
		body = a.settings()
	case 2:
		body = a.diagnostics()
	case 3:
		body = a.componentsPage()
	case 4:
		body = a.toolsPage()
	case 5:
		body = a.projectsPage()
	case 6:
		body = a.agentConnectionPage()
	case 7:
		body = a.appearancePage()
	case pageModels:
		body = a.modelsPage()
	default:
		body = a.overview()
	}
	foot := fairy.Row(small(a.status).Grow(1).MinW(0).Ellipsis().TooltipWhenTruncated(), small(a.version).Shrink(0), btn("To tray", a.tray != nil && a.tray.ready, a.hide), btn("Exit", !a.working, a.requestExit)).Align(layout.AlignCenter).Gap(8).Pad(10).BorderEdges(1, 0, 0, 0, border)
	return fairy.Col(fairy.Row(side, body.Grow(1).MinW(0).HFull().ScrollY().Pad(14)).Grow(1).MinH(0).WFull(), foot).WFull().HFull()
}
func (a *desktop) overview() *fairy.El {
	state, details := a.gatewayState()
	if a.working {
		state += " · operation"
	}
	list := []*fairy.El{heading("System overview"), small("Model and development tool management")}

	if a.snapshot.Running && a.snapshot.State.Uncertain {
		list = append(list, panel(text("Safety lock").Color(alert).Weight(600), small("This does not confirm that external tasks have stopped."), btn(map[bool]string{true: "Confirmed: external tasks completed", false: "I have checked that external tasks have completed"}[a.recoverConfirm], !a.working, func() { a.recoverConfirm = !a.recoverConfirm }), btn("Restore admission", a.recoverConfirm && !a.working, a.recover)))
	}
	if a.exitConfirm {
		list = append(list, panel(text("Exit gateway?").Weight(600), small("Active HTTP requests may be interrupted. Hermes may continue independently."), fairy.Row(btn("Yes, exit", !a.working, func() { a.exitConfirm = false; a.quitting = true; a.stop() }), btn("Cancel", true, func() { a.exitConfirm = false })).Gap(8)))
	}
	list = append(list, a.contourCards(), a.resourcePanel(), panel(text(state).Weight(600).FontSize(18), small(details), small("Gateway address: "+a.cfg.Listen), fairy.Row(primaryBtn("Check API", !a.working, func() { a.inspect(false) }), btn("Start", !a.working && !a.snapshot.Running, a.start), btn("Stop", !a.working && a.snapshot.Running, a.stop), btn("Diagnostics", true, func() { a.navigate(2) })).Gap(7).Wrap()))
	list = append(list, small("Catalog status does not establish inference; a connected DevKit does not establish build success."))
	return fairy.Col(list...).Gap(12).WFull()
}
func (a *desktop) settings() *fairy.El {
	edit := !a.working && !a.snapshot.Running && a.configOK
	list := []*fairy.El{heading("Settings"), small(a.path), small("Changes take effect after saving and starting. Keys are protected by the current user's DPAPI."), small(fmt.Sprintf("Configuration v%d. In v2, an empty URL disables the provider; disable its automatic startup as well.", a.cfg.Version)), panel(text("Local connections").Weight(600), a.field("Gateway address", "listen", &a.cfg.Listen, edit, false), a.field("Agent API /v1 (Hermes and similar)", "hurl", &a.cfg.Hermes.BaseURL, edit, false), a.field("Timeout, seconds", "timeout", &a.timeout, edit, false)), panel(text("Models and tools").Weight(600), a.field("Agent model / profile ID", "hmodel", &a.cfg.Hermes.Model, edit, false), btn("Models and runtimes", true, func() { a.navigate(pageModels) }), btn("Auto-select IDs from catalogs", edit, func() { a.inspect(true) }), btn("Configure app launch", !a.working, func() { a.navigate(3) })), panel(text("RAM admission threshold").Weight(600), small("Minimum available system RAM before starting a task. 0 disables the threshold. Does not limit backend memory."), a.field("Minimum available RAM, MiB", "host-ram-floor", &a.hostRAMFloor, edit, false)), panel(text("Tool limits (retained for the next stage)").Weight(600), small("Limits for a separate Job Object. Existing caps can only be reduced; lower limits may prevent test builds."), a.field("CPU, % (1–25)", "tool-cpu", &a.toolCPU, edit, false), a.field("Committed memory, MiB (128–2048)", "tool-ram", &a.toolRAM, edit, false), a.field("Active processes (1–8)", "tool-processes", &a.toolProcesses, edit, false)), panel(text("Local API keys").Weight(600), a.secret("Hermes API key", a.cfg.Hermes.KeyEnv, edit), a.secret("/v1 access key", a.cfg.UIKeyEnv, edit), a.secret("/inference/v1 key", a.cfg.InferenceKeyEnv, edit), btn(map[bool]string{true: "Hide keys", false: "Show keys for copying"}[a.showKeys], true, func() { a.showKeys = !a.showKeys })), fairy.Row(btn("Save", edit, a.save), btn("Reload settings", !a.working && !a.snapshot.Running, a.load), btn("Start", !a.working && !a.snapshot.Running && a.hasConfig && !a.edited, a.start)).Gap(7).Wrap()}
	if a.cfg.Version == 1 {
		list = append(list, panel(small("Configuration v1 requires two backends. Migrate to v2 without changing existing addresses or keys; disable Hermes manually if needed."), btn("Migrate to v2", edit, func() { a.cfg.Version = 2; a.edited = true })))
	}
	return fairy.Col(list...).Gap(12).WFull()
}
func (a *desktop) diagnostics() *fairy.El {
	list := []*fairy.El{heading("Diagnostics"), btn("Refresh checks", !a.working, func() { a.inspect(false) }), small("Passive checks of APIs, model catalogs and tool files. Does not run LLMs, builds or OCR."), small("With the gateway stopped, select an ID from the verified catalog and save it in settings.")}
	if a.report != nil {
		for idx, v := range []struct {
			name string
			c    core.Catalog
		}{{"Model provider", a.report.Unsloth}, {"Agent provider", a.report.Hermes}} {
			s := "Unavailable"
			if v.c.Issue == "disabled" {
				s = "Disabled"
			}
			if v.c.Available {
				s = "Available"
			}
			p := []*fairy.El{text(v.name + " — " + s).Weight(600)}
			if v.c.Issue != "" {
				p = append(p, small(v.c.Issue))
			}
			for _, id := range v.c.Models {
				p = append(p, small(id))
				if a.canChooseCatalog(idx, id, v.c) {
					p = append(p, btn("Select this ID", true, func() { a.chooseCatalog(idx, id) }))
				}
			}
			if n := a.modelCounts[idx] - len(v.c.Models); n > 0 {
				p = append(p, small(fmt.Sprintf("%d more IDs; full list via doctor", n)))
			}
			if len(v.c.Missing) > 0 {
				p = append(p, small("Missing: "+strings.Join(v.c.Missing, ", ")))
			}
			list = append(list, panel(p...))
		}
		list = append(list, panel(text("Hermes capabilities").Weight(600), small(fmt.Sprintf("%+v", a.report.HermesCapabilities)), small(fmt.Sprintf("Handshake: Unsloth %s · Hermes %s · Chat %s", a.report.Handshake.Unsloth, a.report.Handshake.Hermes, a.report.Handshake.HermesChat))))
	}
	if a.snapshot.Running || a.report != nil {
		var h core.TransportHealth
		if a.snapshot.Running {
			h = a.snapshot.Health
		} else {
			h = a.report.Transport
		}
		line := func(name string, s adapter.PathSnapshot) string {
			return fmt.Sprintf("%s: %s · HTTP %d · %d ms · responses: %d / rejected: %d / uncertain: %d", name, s.State, s.LastHTTPStatus, s.HeaderLatencyMS, s.ValidatedCompletions, s.RejectedCompletions, s.AmbiguousCompletions)
		}
		list = append(list, panel(text("Transport · passive observations").Weight(600), small(line("Unsloth", h.Unsloth)), small(line("Hermes", h.Hermes)), small("HTTP status does not establish end-to-end integrity or external task completion.")))
	}
	if a.inventory != nil {
		p := []*fairy.El{text("Legacy tools (disabled)").Weight(600), small(a.inventory.Root)}
		for _, i := range a.inventory.Items {
			v := i.State
			if v == "present" {
				v = "found"
			}
			p = append(p, small(i.Path+" — "+v))
		}
		list = append(list, panel(p...))
	}
	if a.snapshot.Running {
		list = append(list, panel(text("Known Run Hermes status").Weight(600), themedInput(a.runID, func(s string) { a.runID = s }).Key("run-id").Pad(8).Border(1, border).WFull(), btn("Check Run", !a.working && a.runID != "", a.inspectRun), small(a.runResult)))
	}
	return fairy.Col(list...).Gap(12).WFull()
}

// GUI calls controllers; it never constructs arbitrary commands or changes
// the registry / installed third-party configuration.
func (a *desktop) discoverApps() {
	if a.working || a.quitting {
		return
	}
	a.working = true
	a.status = "Discovering Windows applications…"
	a.refresh()
	go func() {
		r, e := a.client.Discover()
		fairy.Go(func() {
			a.working = false
			if e != nil {
				a.status = "Search: " + e.Error()
				a.refresh()
				return
			}
			a.appReport = &r
			a.status = "Search complete. Select a detected path or enter your own."
			a.refresh()
		})
	}()
}
func (a *desktop) launchOne(app components.App) {
	if a.working || a.quitting {
		return
	}
	target, base := a.cfg.UnslothLaunch, a.cfg.Unsloth.BaseURL
	if app == components.Hermes {
		target, base = a.cfg.HermesLaunch, a.cfg.Hermes.BaseURL
	}
	a.working = true
	a.status = "Launch request for " + string(app) + "…"
	a.refresh()
	go func() {
		msg, e := a.client.Launch(app, target, base)
		fairy.Go(func() {
			a.working = false
			if e != nil {
				msg = e.Error()
			}
			a.appResult = string(app) + ": " + msg
			a.status = "Application launch: see Components."
			a.refresh()
		})
	}()
}
func (a *desktop) componentsPage() *fairy.El {
	edit := !a.working && !a.snapshot.Running && a.configOK
	list := []*fairy.El{heading("Components"), small("Search App Paths, installation registry data, known directories and running processes. No registry changes."), btn("Find Unsloth and Hermes", !a.working, a.discoverApps), panel(text("Selected launch paths").Weight(600), a.field("Unsloth EXE / shell:AppsFolder…", "launch-u", &a.cfg.UnslothLaunch, edit, false), btn("Open Unsloth", !a.working && a.cfg.UnslothLaunch != "", func() { a.launchOne(components.Unsloth) }), a.field("Hermes EXE / shell:AppsFolder…", "launch-h", &a.cfg.HermesLaunch, edit, false), btn("Open Hermes", !a.working && a.cfg.HermesLaunch != "", func() { a.launchOne(components.Hermes) }), btn(map[bool]string{true: "Autostart: enabled", false: "Autostart: disabled"}[a.cfg.AutoLaunch], edit, func() { a.cfg.AutoLaunch = !a.cfg.AutoLaunch; a.edited = true }), small("Enabling autostart permits the selected applications to open after gateway startup. A busy port or running process prevents duplicate launch. Starting an EXE does not establish API readiness."), btn("Save settings", edit, a.save), small(a.appResult))}
	if a.appReport != nil {
		for i, v := range a.appReport.Candidates {
			if i >= 40 {
				list = append(list, small("Other candidates are available via discover."))
				break
			}
			c := v
			state := "found"
			if c.Running {
				state = "running"
			}
			list = append(list, panel(text(string(c.App)+" · "+state).Weight(600), small(c.Target), small(c.Source), btn("Select path", edit && c.Kind == "exe", func() {
				if c.App == components.Unsloth {
					a.cfg.UnslothLaunch = c.Target
				} else {
					a.cfg.HermesLaunch = c.Target
				}
				a.edited = true
				a.status = "Path selected. Review and save settings."
			})))
		}
		for _, w := range a.appReport.Warnings {
			list = append(list, small(w))
		}
	}
	list = append(list, small("MSIX: if the EXE is not found, enter a verified AUMID prefixed with shell:AppsFolder\\. Exit Unsloth/Hermes normally; the gateway does not take ownership of their processes or terminate external tasks."))
	return fairy.Col(list...).Gap(12).WFull()
}
func providerDisplay(enabled bool, url string) string {
	if !enabled {
		return "disabled"
	}
	return url
}

func jobMetricsText(j *toolchain.JobMetrics) string {
	if j == nil {
		return "Job Object accounting: no data"
	}
	lines := []string{}
	if a := j.Accounting; a != nil {
		lines = append(lines, fmt.Sprintf("CPU: %.3f s · lifetime processes: %d · terminated by limit: %d · I/O read/write/other: %d / %d / %d bytes", float64(a.CPUTime100ns)/1e7, a.TotalProcesses, a.LimitTerminatedProcesses, a.ReadBytes, a.WriteBytes, a.OtherBytes))
	}
	if j.PeakProcessMemoryBytes != nil {
		lines = append(lines, fmt.Sprintf("Peak process memory: %.1f MiB", float64(*j.PeakProcessMemoryBytes)/(1<<20)))
	}
	if j.PeakJobMemoryBytes != nil {
		lines = append(lines, fmt.Sprintf("Peak job memory (OS counter): %.1f MiB", float64(*j.PeakJobMemoryBytes)/(1<<20)))
	}
	return strings.Join(lines, "; ")
}

func (a *desktop) setToolDraft(l toolpolicy.Limits) {
	a.toolCPU = strconv.FormatUint(uint64(l.CPUPercent), 10)
	a.toolRAM = strconv.FormatUint(uint64(l.MemoryMiB), 10)
	a.toolProcesses = strconv.FormatUint(uint64(l.Processes), 10)
}
