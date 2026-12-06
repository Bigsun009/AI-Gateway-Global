package desktop

import (
	"aigateway/internal/config"
	"aigateway/internal/workspace"
	"github.com/myparsleycat/fairy"
)

// Read-only Fairy inputs permit selection/copy without allowing editing.
func connectionValue(label, id, value string) *fairy.El {
	return fairy.Col(small(label), themedInput(value, nil).Key(id).WFull().Pad(8).Border(1, border)).Gap(4).WFull()
}

func (a *desktop) agentConnectionPage() *fairy.El {
	list := []*fairy.El{heading("Agent connection"), small("Unsloth Desktop and other agents: configure API and MCP without editing files manually. Connect the model backend in Models and runtimes.")}
	if !a.snapshot.Running || !a.hasConfig || a.edited {
		list = append(list, panel(text("Configure and start AI Gateway first"), small("Enter the backend API, key and model ID. Save the settings and start the gateway."), btn("Models and runtimes", true, func() { a.navigate(pageModels) })))
		return fairy.Col(list...).Gap(12).WFull()
	}
	base := "http://" + a.cfg.Listen
	nodes := []*fairy.El{text("Model API · Settings → Connections").Weight(600), connectionValue("Base URL", "connect-api", base+"/v1"), small("In Unsloth, select a compatible OpenAI / llama.cpp provider and load its model list.")}
	if a.cfg.ModelEnabled() {
		nodes = append(nodes, connectionValue("Public model ID", "connect-model", config.ChatAlias), small("Configured target (loading not confirmed): "+a.cfg.Unsloth.Model))
	}
	if a.cfg.AgentEnabled() {
		nodes = append(nodes, connectionValue("External agent profile ID", "connect-agent", config.AgentAlias))
	}
	if a.showKeys {
		nodes = append(nodes, connectionValue("API Key", "connect-key", a.keys[a.cfg.UIKeyEnv]))
	}
	nodes = append(nodes, btn("Check backend API", !a.working, func() { a.inspect(false) }))
	list = append(list, panel(nodes...))
	mcp := []*fairy.El{text("MCP · model metadata (read-only)").Weight(600), connectionValue("Server URL · Streamable HTTP", "connect-mcp", base+"/mcp/metadata"), small("Add a custom server in the chat's MCP menu. Set the Authorization header. The model_routes tool reports the ID, role, address and last catalog check. Native runtime and loading are not yet verified.")}
	if a.showKeys {
		mcp = append(mcp, connectionValue("Authorization value", "connect-mcp-key", "Bearer "+config.MetadataKey(a.keys[a.cfg.UIKeyEnv])))
	}
	list = append(list, panel(mcp...), btn(map[bool]string{true: "Hide keys", false: "Show keys for copying"}[a.showKeys], true, func() { a.showKeys = !a.showKeys }), panel(text("Project and build access").Weight(600), small("Separate permissions. The existing project MCP is bound to the gateway-hermes request. This section does not grant file or build access to an external agent."), btn("Open projects", true, func() {
		a.page = 5
		a.showKeys = false
		if !a.projectLoaded && !a.working {
			a.projectAction(workspace.Command{Op: workspace.CatalogView})
		}
	})))
	return fairy.Col(list...).Gap(12).WFull()
}
