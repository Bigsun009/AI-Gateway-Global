package desktop

import (
	"aigateway/internal/core"
	"aigateway/internal/workspace"
	"fmt"
	"github.com/myparsleycat/fairy"
	"golang.org/x/sys/windows"
	"path"
	"strings"
)

// All workspace operations go through the running Core or the same service
// ownership lock when stopped. No project filesystem I/O in Fairy callbacks.
func (a *desktop) projectAction(cmd workspace.Command) {
	if a.working || a.quitting {
		return
	}
	a.working = true
	a.grantWriteConfirm = false
	a.projectMessage = "Project operation…"
	if cmd.Op == workspace.PreviewFile || cmd.Op == workspace.ListDirectory {
		a.projectPreview = ""
	}
	a.refresh()
	go func() {
		result, err := a.client.Projects(cmd)
		if err == nil && (cmd.Op == workspace.ResolveFolder || cmd.Op == workspace.ResolveManagedFolder) {
			var v, p *uint16
			v, err = windows.UTF16PtrFromString("open")
			if err == nil {
				p, err = windows.UTF16PtrFromString(result.Folder)
			}
			if err == nil {
				err = windows.ShellExecute(0, v, p, nil, nil, 1)
			}
		}
		fairy.Go(func() {
			a.working = false
			if result.Catalog.Version == 1 {
				a.projects = result.Catalog
				a.projectLoaded = true
			}
			if (cmd.Op == workspace.CatalogView || cmd.Op == workspace.SetManagedRoot) && err == nil {
				a.managedRoot = result.Folder
				a.managedRootInput = result.Folder
			}
			if err != nil {
				a.projectMessage = "Error: " + err.Error()
				a.refresh()
				return
			}
			a.projectMessage = "Done."
			switch cmd.Op {
			case workspace.SetManagedRoot:
				a.projectDirectory = nil
				a.projectPreview = ""
				a.projectBrowseID = ""
			case workspace.ImportAttachment:
				a.attachmentPath = ""
				a.projectMessage = "Attachment imported: " + result.Text
			case workspace.RegisterProject, workspace.CreateProject:
				a.projectName = ""
				a.projectPath = ""
			case workspace.UnregisterProject:
				a.projectRemove = ""
				a.projectBrowseID = ""
				a.projectDirectory = nil
				a.projectPreview = ""
			case workspace.ListDirectory:
				a.projectBrowseID = cmd.ID
				a.projectRel = cmd.Path
				a.projectDirectory = result.Directory
				a.projectPreview = ""
			case workspace.PreviewFile:
				a.projectPreview = cmd.Path + "\n\n" + result.Text
			}
			a.refresh()
		})
	}()
}
func projectInput(label, key string, p *string, editable bool) *fairy.El {
	return fairy.Col(small(label), themedInput(*p, func(s string) {
		if editable {
			*p = s
		}
	}).Key(key).PadXY(10, 8).WFull().Fill(paper).Border(1, border).Radius(4).Disabled(!editable)).Gap(4).WFull()
}
func (a *desktop) projectsPage() *fairy.El {
	ready := !a.working
	edit := ready
	if a.snapshot.Running {
		st := a.snapshot.State
		edit = edit && !st.UIActive && !st.InferenceActive && !st.Uncertain
	}
	list := []*fairy.El{heading("Projects"), small("Working files remain in folders you choose outside AI Gateway. The registry is local. MCP admission limits gateway operations; Hermes's own file tools are not isolated."), btn("Refresh list", ready, func() { a.projectAction(workspace.Command{Op: workspace.CatalogView}) }), small(a.projectMessage), panel(text("Connect project").Weight(600), projectInput("Name", "project-name", &a.projectName, edit), projectInput("Absolute path (outside the application folder)", "project-path", &a.projectPath, edit), fairy.Row(btn("Connect existing", edit, func() {
		a.projectAction(workspace.Command{Op: workspace.RegisterProject, Name: a.projectName, Path: a.projectPath})
	}), btn("Create new", edit, func() {
		a.projectAction(workspace.Command{Op: workspace.CreateProject, Name: a.projectName, Path: a.projectPath})
	})).Wrap().Gap(7), small("Creation requires a nonexistent folder with an existing parent. Connecting an existing folder does not change any of its files."))}
	list = append(list, panel(text("Project and file storage").Weight(600), small("Current root: "+a.managedRoot), projectInput("Existing folder outside the application and source projects", "managed-root", &a.managedRootInput, edit), small("Changing the path does not move or delete files. Admission is denied if configured storage is unavailable. This policy applies only to Gateway operations."), btn("Save root", edit, func() {
		if strings.TrimSpace(a.managedRootInput) == "" {
			a.projectMessage = "Specify an existing folder."
			a.refresh()
			return
		}
		a.projectAction(workspace.Command{Op: workspace.SetManagedRoot, Path: a.managedRootInput})
	}), projectInput("Absolute path to import (up to 64 MiB)", "attachment-path", &a.attachmentPath, edit), btn("Import attachment into active project", edit && a.managedRoot != "" && a.projects.Active != "", func() {
		a.projectAction(workspace.Command{Op: workspace.ImportAttachment, ID: a.projects.Active, Path: a.attachmentPath})
	})))
	list = append(list, a.grantPanel(ready, edit))
	if a.projects.Active != "" {
		list = append(list, btn("Clear active project selection", edit, func() { a.projectAction(workspace.Command{Op: workspace.SelectProject}) }))
	}
	for _, p := range a.projects.Projects {
		p := p
		label := p.Name
		if p.ID == a.projects.Active {
			label += " · active"
		}
		nodes := []*fairy.El{text(label).Weight(600), small(p.Root), fairy.Row(btn("Select", edit && p.ID != a.projects.Active, func() { a.projectAction(workspace.Command{Op: workspace.SelectProject, ID: p.ID}) }), btn("Files", ready, func() { a.projectAction(workspace.Command{Op: workspace.ListDirectory, ID: p.ID, Path: "."}) }), btn("Explorer", ready, func() { a.projectAction(workspace.Command{Op: workspace.ResolveFolder, ID: p.ID}) })).Wrap().Gap(6)}
		if a.projectRemove == p.ID {
			nodes = append(nodes, small("Remove registry entry only? Files will be retained."), fairy.Row(btn("Confirm", edit, func() { a.projectAction(workspace.Command{Op: workspace.UnregisterProject, ID: p.ID}) }), btn("Cancel", ready, func() { a.projectRemove = "" })).Gap(6))
		} else {
			nodes = append(nodes, btn("Disconnect project", edit, func() { a.projectRemove = p.ID }))
		}
		if a.managedRoot != "" {
			nodes = append(nodes, btn("Storage folder", ready, func() { a.projectAction(workspace.Command{Op: workspace.ResolveManagedFolder, ID: p.ID}) }), btn("Attachments and results", ready, func() { a.projectAction(workspace.Command{Op: workspace.ListDirectory, ID: p.ID, Path: "@managed"}) }))
		}
		list = append(list, panel(nodes...))
	}
	if d := a.projectDirectory; d != nil {
		nodes := []*fairy.El{text("Files · " + d.Path).Weight(600), small("Read-only view; up to 200 entries per folder, text up to 16 KiB.")}
		if d.Path != "." {
			nodes = append(nodes, btn("Up one level", ready, func() {
				a.projectAction(workspace.Command{Op: workspace.ListDirectory, ID: a.projectBrowseID, Path: path.Dir(d.Path)})
			}))
		}
		for _, e := range d.Entries {
			e := e
			label := e.Name
			if e.Kind == "directory" {
				label = "[Folder] " + label
			}
			if e.Kind == "other" {
				nodes = append(nodes, small(label+" · link / special object"))
				continue
			}
			nodes = append(nodes, btn(label, ready, func() {
				op := workspace.PreviewFile
				if e.Kind == "directory" {
					op = workspace.ListDirectory
				}
				a.projectAction(workspace.Command{Op: op, ID: a.projectBrowseID, Path: path.Join(d.Path, e.Name)})
			}).WFull())
		}
		if d.Truncated {
			nodes = append(nodes, small("Only the first part of the directory is shown."))
		}
		list = append(list, panel(nodes...))
	}
	if a.projectPreview != "" {
		list = append(list, panel(text("File text").Weight(600), small(strings.ReplaceAll(a.projectPreview, "\r\n", "\n")), btn("Close text", ready, func() { a.projectPreview = "" })))
	}
	if !edit && ready {
		list = append(list, small("Registry changes are blocked until active requests complete and admission is confirmed."))
	}
	list = append(list, small(fmt.Sprintf("Projects: %d / %d", len(a.projects.Projects), workspace.MaxProjects)))
	return fairy.Col(list...).Gap(12).WFull()
}

// Tokens are revealed only on explicit grant issuance, never saved to config.
func (a *desktop) issueGrant(write bool) {
	if a.working || !a.snapshot.Running {
		return
	}
	a.working = true
	a.grantWriteConfirm = false
	a.grantToken = ""
	a.refresh()
	go func() {
		token, err := a.client.Grant(write)
		v, se := a.client.Status()
		fairy.Go(func() {
			if se == nil {
				a.applyStatus(v)
			}
			a.working = false
			if err != nil {
				a.projectMessage = "Admission error: " + err.Error()
			} else if a.snapshot.Running {
				a.grantToken = token
				a.projectMessage = "Access granted. Configure the Hermes header before submitting the task."
			}
			a.refresh()
		})
	}()
}
func (a *desktop) grantPanel(ready, edit bool) *fairy.El {
	nodes := []*fairy.El{text("Agent project access").Weight(600), small("For the next gateway-hermes request only. Valid for 30 minutes. Enter the MCP URL and separate token in a Hermes test profile. Do not include the model token in a prompt.")}
	var st core.GrantStatus
	var ok bool
	if a.snapshot.Running {
		st, ok = a.snapshot.Grant, a.snapshot.HasGrant
	}
	if ok {
		name := st.Project
		for _, p := range a.projects.Projects {
			if p.ID == st.Project {
				name = p.Name
			}
		}
		nodes = append(nodes, small(fmt.Sprintf("Project: %s · permissions: %s · %s · calls: %d/64", name, map[bool]string{true: "read + new results", false: "read"}[st.Writable], map[bool]string{true: "active", false: "waiting for request"}[st.Active], st.Calls)), small("Task ID: "+st.ID), small("Valid until: "+st.Expires.Local().Format("15:04:05")), small("MCP address · "+a.snapshot.MCPURL))
		if a.grantToken != "" {
			nodes = append(nodes, small("Enter the address above and the access token in the MCP client settings. If the client requests an HTTP header, use Authorization with the Bearer prefix."), themedInput(a.grantToken, func(string) {}).Key("workspace-grant-token").WFull().Pad(8).Border(1, border), btn("Hide token", ready, func() { a.grantToken = "" }))
		}
		nodes = append(nodes, btn("Revoke access", ready, func() { a.revokeGrant() }))
	} else {
		a.grantToken = ""
		enable := ready && edit && a.snapshot.Running && a.projects.Active != ""
		for _, p := range a.projects.Projects {
			if p.ID == a.projects.Active {
				nodes = append(nodes, small("Project for new grant: "+p.Name))
				break
			}
		}
		nodes = append(nodes, btn("Allow read", enable, func() { a.issueGrant(false) }), btn("Allow read and new results", enable, func() { a.grantWriteConfirm = true }))
		if a.grantWriteConfirm {
			nodes = append(nodes, small("Confirm creation of new text files only in the task folder assigned by Gateway. Source files are not overwritten."), btn("Confirm write", enable, func() { a.issueGrant(true) }), btn("Cancel", ready, func() { a.grantWriteConfirm = false }))
		}
	}
	return panel(nodes...)
}

func (a *desktop) revokeGrant() {
	if !a.snapshot.Running || a.working {
		return
	}
	a.working = true
	a.grantToken = ""
	a.refresh()
	go func() {
		err := a.client.Revoke()
		v, se := a.client.Status()
		fairy.Go(func() {
			if se == nil {
				a.applyStatus(v)
			}
			a.working = false
			if err != nil {
				a.projectMessage = "Revocation error: " + err.Error()
			} else {
				a.projectMessage = "Access revoked."
			}
			a.refresh()
		})
	}()
}
