package desktop

import (
	"aigateway/internal/devkit"
	"aigateway/internal/workspace"
	"context"
	"fmt"
	"github.com/myparsleycat/fairy"
	"golang.org/x/sys/windows"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var browseForFolder = shell32.NewProc("SHBrowseForFolderW")
var folderPath = shell32.NewProc("SHGetPathFromIDListEx")
var coTaskMemFree = syscall.NewLazyDLL("ole32.dll").NewProc("CoTaskMemFree")

type folderBrowseInfo struct {
	owner, root         uintptr
	displayName, title  *uint16
	flags               uint32
	callback, parameter uintptr
	image               int32
}

func (a *desktop) chooseDevKitFolder() {
	title, _ := windows.UTF16PtrFromString("Select the extracted DevKit folder")
	var display [windows.MAX_PATH]uint16
	info := folderBrowseInfo{
		owner: a.window.HWND(), displayName: &display[0], title: title,
		flags: 0x0001 | 0x0040, // BIF_RETURNONLYFSDIRS | BIF_NEWDIALOGSTYLE
	}
	// Fairy's UI thread has already initialized OLE.
	pidl, _, _ := browseForFolder.Call(uintptr(unsafe.Pointer(&info)))
	if pidl == 0 {
		return
	}
	defer coTaskMemFree.Call(pidl)
	var path [32768]uint16
	ok, _, _ := folderPath.Call(pidl, uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)), 0)
	if ok == 0 {
		a.devkitEditPath = true
		a.devkitNotice = "Enter the full path to the DevKit folder."
		a.refresh()
		return
	}
	a.checkDevKitLocation(windows.UTF16ToString(path[:]), false)
}

func (a *desktop) checkDevKitLocation(path string, initial bool) {
	if a.devkitLocationBusy || a.quitting || a.toolCancel != nil {
		return
	}
	a.devkitLocationBusy = true
	a.devkitNotice = ""
	page := a.page
	a.refresh()
	go func() {
		v, err := a.client.ConnectDevKit(path)
		fairy.Go(func() {
			a.devkitLocationBusy = false
			if a.quitting {
				return
			}
			if err != nil {
				a.devkitNotice = "Failed to connect DevKit. " + err.Error()
				a.refresh()
				return
			}
			previous := a.devkitConnection
			a.devkitConnection = v
			if previous.Root != v.Root || previous.Catalog.Revision != v.Catalog.Revision {
				a.devkitCheck = nil
				a.devkitCheckMessage = ""
			}
			if v.Issue != "" {
				a.devkitEditPath = false
				if initial && a.page == page && !a.snapshot.Running {
					a.page = 4
					a.show()
				}
			} else if path != "" {
				a.devkitEditPath = false
			}
			if !a.devkitEditPath {
				a.devkitPath = v.Root
			}
			a.refresh()
		})
	}()
}

func (a *desktop) toolsPage() *fairy.El {
	v := a.devkitConnection
	busy := a.devkitLocationBusy
	editable := !busy && !a.working && !a.quitting
	connected := v.Issue == "" && v.Catalog.Version != ""
	var title string
	switch {
	case busy:
		title = "Reading catalog…"
	case !connected:
		title = "DevKit not connected"
	default:
		title = "DevKit connected · " + strings.TrimSpace(v.Catalog.Version+" "+v.Catalog.Set)
	}
	setup := []*fairy.El{text(title).Weight(600).FontSize(18)}
	if connected {
		setup = append(setup, small(fmt.Sprintf("%d active components · %d catalog entries", v.Catalog.Active, len(v.Catalog.Components))))
	}
	if v.Root != "" {
		setup = append(setup, small(v.Root))
	}
	if v.Issue != "" {
		setup = append(setup, small("Select the extracted DevKit folder. "+v.Issue))
	} else if v.Catalog.Index == "invalid" {
		setup = append(setup, small("Machine index is corrupted or incompatible. Gateway reads installed components from manifests."))
	}
	if a.devkitNotice != "" {
		setup = append(setup, small(a.devkitNotice))
	}
	action := "Connect folder…"
	if connected {
		action = "Change folder…"
	}
	setup = append(setup, fairy.Row(
		btn(action, editable, a.chooseDevKitFolder),
		btn("Enter path", editable && !a.devkitEditPath, func() { a.devkitEditPath = true }),
		btn("Refresh", editable, func() { a.checkDevKitLocation("", false) }),
	).Gap(7).Wrap())
	if a.devkitEditPath {
		setup = append(setup,
			themedInput(a.devkitPath, func(s string) {
				if editable {
					a.devkitPath = s
				}
			}).Key("devkit-location").Pad(8).Border(1, border).WFull().Disabled(!editable),
			fairy.Row(btn("Connect", editable, func() {
				path := strings.TrimSpace(a.devkitPath)
				if path == "" {
					a.devkitNotice = "Enter the full path to the DevKit folder."
					return
				}
				a.checkDevKitLocation(path, false)
			}), btn("Cancel", editable, func() {
				a.devkitPath = v.Root
				a.devkitEditPath = false
			})).Gap(7).Wrap())
	}
	list := []*fairy.El{heading("AI DevKit"), panel(setup...), a.devkitAgentPanel(editable)}
	if connected || a.toolCancel != nil {
		list = append(list, a.devKitCheckPanel(editable && connected))
	}
	if connected && len(v.Catalog.Components) > 0 {
		label := "Show contents"
		if a.devkitShowContents {
			label = "Hide contents"
		}
		list = append(list, btn(label, true, func() { a.devkitShowContents = !a.devkitShowContents }))
		if a.devkitShowContents {
			for _, c := range v.Catalog.Components {
				rows := []*fairy.El{text(c.Name + " " + c.Version).Weight(600), small(c.Path)}
				if c.Purpose != "" {
					rows = append(rows, small(c.Purpose))
				}
				state := map[string]string{
					"declared_present_unverified":         "Active component",
					"manual_tool":                         "Manual tool",
					"distribution_archive":                "Deployment archive",
					"local_installation_archive":          "Local installer",
					"source_archive_dependencies_missing": "Source package · dependencies required",
				}
				list = append(list, panel(append(rows, small(state[c.State]))...))
			}
		}
	}
	return fairy.Col(list...).Gap(12).WFull()
}

func (a *desktop) devkitAgentPanel(editable bool) *fairy.El {
	tools := a.devkitConnection.AgentTools()
	nodes := []*fairy.El{text("Agent access").Weight(600)}
	if len(tools) == 0 {
		return panel(append(nodes, small("Connect DevKit to expose its tools through MCP."))...)
	}
	switch {
	case a.snapshot.MCPURL == "":
		nodes = append(nodes, small("Start the Gateway API to connect an agent."))
	case !a.snapshot.HasGrant:
		nodes = append(nodes, small("Select a project and grant agent access in Projects."))
	case !a.snapshot.Grant.Active:
		nodes = append(nodes, small("Access granted. Tools can be called once the task starts."))
	default:
		nodes = append(nodes, small("DevKit tools are available to the current task."))
	}
	labels := map[string]string{
		devkit.AgentInventory: "catalog", devkit.AgentComponent: "component details",
		devkit.AgentVerify: "component file verification",
	}
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, labels[tool])
	}
	nodes = append(nodes, small("Available through MCP: "+strings.Join(names, ", ")+"."))
	if a.snapshot.MCPURL != "" {
		nodes = append(nodes, small(a.snapshot.MCPURL))
	}
	nodes = append(nodes, btn("Go to project access", editable, func() {
		a.page = 5
		if !a.projectLoaded {
			a.projectAction(workspace.Command{Op: workspace.CatalogView})
		}
	}))
	return panel(nodes...)
}

func (a *desktop) runDevKitCheck() {
	if a.working || a.devkitLocationBusy || a.quitting {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	done := make(chan struct{})
	a.toolCancel = cancel
	a.toolDone = done
	a.working = true
	a.devkitCheck = nil
	a.devkitCheckMessage = "Checking catalog and manifest…"
	a.refresh()
	go func() {
		defer close(done)
		r, err := a.client.CheckDevKit(ctx, func(n, total int, id string) {
			fairy.GoQuiet(func() {
				if a.toolDone == done && ctx.Err() == nil {
					a.devkitCheckMessage = fmt.Sprintf("Versions checked: %d of %d · %s", n, total, id)
					a.refresh()
				}
			})
		})
		state := ctx.Err()
		cancel()
		fairy.Go(func() {
			a.toolCancel = nil
			a.toolDone = nil
			a.working = false
			switch {
			case state == context.Canceled:
				a.devkitCheckMessage = "Check canceled."
			case state == context.DeadlineExceeded:
				a.devkitCheckMessage = "DevKit check timed out."
			case err != nil:
				a.devkitCheckMessage = "Check interrupted: " + err.Error()
			default:
				a.devkitCheck = &r
				a.devkitCheckMessage = "Check passed."
				if !r.Passed {
					a.devkitCheckMessage = "Check errors detected."
				}
			}
			a.refresh()
		})
	}()
}

func (a *desktop) devKitCheckPanel(editable bool) *fairy.El {
	rows := []*fairy.El{
		text("DevKit verification").Weight(600),
		small("Checks files, Windows x64 format and suitability for Go builds and TypeScript checks. Tools are not executed during verification."),
		btn("Check DevKit", editable, a.runDevKitCheck),
	}
	if a.toolCancel != nil {
		rows = append(rows, btn("Cancel check", true, func() {
			a.toolCancel()
			a.devkitCheckMessage = "Canceling check…"
			a.refresh()
		}))
	}
	if a.devkitCheckMessage != "" {
		rows = append(rows, small(a.devkitCheckMessage))
	}
	if r := a.devkitCheck; r != nil {
		files := 0
		for _, component := range r.Components {
			files += component.Files
		}
		rows = append(rows, small(fmt.Sprintf("Files checked: %d", files)))
		label := "Show details"
		if a.devkitShowCheck {
			label = "Hide details"
		}
		rows = append(rows, btn(label, true, func() { a.devkitShowCheck = !a.devkitShowCheck }))
		if !a.devkitShowCheck && r.Passed {
			return panel(rows...)
		}
		labels := map[string]string{
			"location": "Folder", "distribution": "Compatibility", "execution_host": "SDK management",
			"catalog":    "Version catalog",
			"active_set": "Active components", "component_integrity": "Component files",
			"go_build": "Go build", "typescript_check": "TypeScript check",
		}
		status := map[string]string{
			"pass": "OK", "fail": "Error", "warning": "Warning",
			"available": "Static requirements met", "unavailable": "Requirements not met",
		}
		for _, v := range r.Criteria {
			rows = append(rows, small(fmt.Sprintf("%s · %s. %s", labels[v.ID], status[v.Status], v.Message)))
		}
		for _, v := range r.Workflows {
			rows = append(rows, small(fmt.Sprintf("%s · %s. %s", labels[v.ID], status[v.Status], v.Message)))
		}
		for _, v := range r.Components {
			scope := "inactive"
			if v.Active {
				scope = "active"
			}
			detail := fmt.Sprintf("files checked: %d", v.Files)
			if v.Issue != "" {
				detail = "error: " + v.Issue
			}
			rows = append(rows, small(fmt.Sprintf("%s %s · %s · %s", v.ID, v.Version, scope, detail)))
		}
	}
	return panel(rows...)
}
