package transport

import (
	"aigateway/internal/devkit"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
)

func devkitTools(connection devkit.Connection) []map[string]any {
	var tools []map[string]any
	for _, name := range connection.AgentTools() {
		properties := map[string]any{}
		var required []string
		var description string
		switch name {
		case devkit.AgentInventory:
			description = "Read the connected DevKit version, catalogue revision and available components."
		case devkit.AgentComponent:
			description = "Read details and relative paths for one component from the DevKit inventory."
		case devkit.AgentVerify:
			description = "Check file hashes for one active DevKit component against its local manifest."
		}
		if name != devkit.AgentInventory {
			properties["component"] = map[string]any{"type": "string", "maxLength": 64}
			required = []string{"component"}
		}
		schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
		if required != nil {
			schema["required"] = required
		}
		tools = append(tools, map[string]any{
			"name": name, "description": description, "inputSchema": schema,
			"annotations": map[string]bool{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false},
		})
	}
	return tools
}

func devKitToolArgs(name string, args json.RawMessage) (string, error) {
	if name == devkit.AgentInventory {
		if len(args) != 0 && (bytes.Equal(bytes.TrimSpace(args), []byte("null")) || strictJSON(args, &struct{}{}) != nil) {
			return "", fmt.Errorf("inventory takes no arguments")
		}
		return "", nil
	}
	var p struct {
		Component string `json:"component"`
	}
	if strictJSON(args, &p) != nil || len(p.Component) == 0 || len(p.Component) > 64 {
		return "", fmt.Errorf("one component ID required")
	}
	return p.Component, nil
}

func mcpMetadataResult(r *http.Request, value any, err error, fallback string) map[string]any {
	text := fallback
	if err == nil {
		var raw []byte
		raw, err = json.Marshal(value)
		if err == nil {
			text = string(raw)
		}
	}
	out := map[string]any{
		"content": []map[string]string{{"type": "text", "text": text}}, "isError": err != nil,
	}
	version := r.Header.Get("MCP-Protocol-Version")
	if err == nil && (version == "2025-06-18" || version == "2025-11-25") {
		out["structuredContent"] = value
	}
	return out
}
