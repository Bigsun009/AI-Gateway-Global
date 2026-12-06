package transport

import (
	"aigateway/internal/agp"
	"aigateway/internal/core"
	"aigateway/internal/devkit"
	"aigateway/internal/release"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
)

// A deliberately small stateless Streamable HTTP MCP subset. It shares the
// service listener and Core. Workspace and derived read-only metadata
// credentials remain separate from the UI and inference credentials.
func mcpHandler(c *core.Core, listen, metadataKey string) http.HandlerFunc {
	metadataOnly := metadataKey != ""
	slots := make(chan struct{}, 2)
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Host != listen || r.Header.Get("Origin") != "" || r.URL.RawQuery != "" || r.URL.ForceQuery {
			http.Error(w, "forbidden host/origin/query", 403)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "busy", 429)
			return
		}
		auth := r.Header.Get("Authorization")
		token, bearer := strings.CutPrefix(auth, "Bearer ")
		var writable, authorized bool
		if metadataOnly {
			authorized = subtle.ConstantTimeCompare([]byte(token), []byte(metadataKey)) == 1
		} else {
			writable, authorized = c.WorkspacePermissions(token)
		}
		if !bearer || !authorized {
			http.Error(w, "MCP authorization required", 401)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "stateless POST only", 405)
			return
		}
		mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mt != "application/json" {
			http.Error(w, "application/json required", 415)
			return
		}
		if v := r.Header.Get("MCP-Protocol-Version"); v != "" && !mcpVersion(v) {
			http.Error(w, "unsupported protocol version", 400)
			return
		}
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 512<<10))
		if err != nil {
			http.Error(w, "request exceeds limit or unreadable", 413)
			return
		}
		var q struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Method  string          `json:"method"`
			Params  json.RawMessage `json:"params"`
		}
		if strictJSON(b, &q) != nil || q.JSONRPC != "2.0" || q.Method == "" {
			rpcError(w, nil, -32600, "invalid request")
			return
		}
		if len(q.ID) == 0 {
			if q.Method == "notifications/initialized" || q.Method == "notifications/cancelled" {
				w.WriteHeader(202)
				return
			}
			http.Error(w, "unsupported notification", 400)
			return
		}
		if q.ID[0] != '"' && (q.ID[0] < '0' || q.ID[0] > '9') && q.ID[0] != '-' {
			rpcError(w, nil, -32600, "invalid request ID")
			return
		}
		// JSON syntax was checked above; restrict number IDs to integers.
		if q.ID[0] != '"' && bytes.ContainsAny(q.ID, ".eE") {
			rpcError(w, nil, -32600, "invalid request ID")
			return
		}
		send := func(result any) { jsonOut(w, 200, map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": result}) }
		switch q.Method {
		case "initialize":
			var p struct {
				Version      string          `json:"protocolVersion"`
				Capabilities json.RawMessage `json:"capabilities"`
				ClientInfo   json.RawMessage `json:"clientInfo"`
				Meta         json.RawMessage `json:"_meta,omitempty"`
			}
			if strictJSON(q.Params, &p) != nil || p.Version == "" || len(p.ClientInfo) == 0 || len(p.Capabilities) == 0 {
				rpcError(w, q.ID, -32602, "invalid initialization")
				return
			}
			v := p.Version
			if !mcpVersion(v) {
				v = "2025-11-25"
			}
			if metadataOnly {
				send(map[string]any{"protocolVersion": v, "serverInfo": map[string]string{"name": "AI Gateway Model Metadata", "version": release.Version}, "capabilities": map[string]any{"tools": map[string]bool{"listChanged": false}}, "instructions": "Read configured model routes. The model target and endpoint are not proof of the loaded model or native runtime. This connection has no file, build or execution permissions."})
				return
			}
			send(map[string]any{"protocolVersion": v, "serverInfo": map[string]string{"name": "AI Gateway Workspace", "version": release.Version}, "capabilities": map[string]any{"tools": map[string]bool{"listChanged": false}}, "instructions": "Use tools/list to see the workspace and available DevKit tools on this connection. The inventory describes SDKs, it does not execute them. For development tasks, consult stack_task_context and stack_recommendations. Explicit user choices override advisory profiles; preserve existing project decisions and seek agreement for architecture changes. Distinguish target from installed and qualified components. Never install, activate or expand permissions based on recommendations. For files, first call workspace_info; use Gateway list_files, read_text and write_result, not partner-owned directories. A managed root overrides partner defaults for Gateway operations. Do not treat the path as permission to use direct filesystem tools. External tools are not isolated by MCP."})
		case "ping":
			send(map[string]any{})
		case "tools/list":
			if metadataOnly {
				send(map[string]any{"tools": []map[string]any{modelRouteTool()}})
				return
			}
			connection := devkit.InspectConnection(r.Context())
			send(map[string]any{"tools": append(workspaceTools(writable), devkitTools(connection)...)})
		case "tools/call":
			var p struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
				Meta      json.RawMessage `json:"_meta,omitempty"`
			}
			if strictJSON(q.Params, &p) != nil {
				rpcError(w, q.ID, -32602, "invalid tool arguments")
				return
			}
			if metadataOnly {
				var empty struct{}
				if p.Name != "model_routes" || (len(p.Arguments) != 0 && (string(bytes.TrimSpace(p.Arguments)) == "null" || strictJSON(p.Arguments, &empty) != nil)) {
					rpcError(w, q.ID, -32602, "only model_routes without arguments is allowed")
					return
				}
				send(mcpMetadataResult(r, modelRouteSnapshot(c), nil, "metadata unavailable"))
				return
			}
			if devkit.IsAgentTool(p.Name) {
				component, err := devKitToolArgs(p.Name, p.Arguments)
				if err != nil {
					rpcError(w, q.ID, -32602, err.Error())
					return
				}
				ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
				defer cancel()
				value, callErr := c.WorkspaceToolContext(ctx, token, p.Name, component, "")
				send(mcpMetadataResult(r, value, callErr, "DevKit operation unavailable. Check the current catalogue, selected component and active task grant."))
				return
			}
			if p.Name == "stack_recommendations" || p.Name == "stack_task_context" || p.Name == "workspace_info" {
				var a struct {
					Profile string `json:"profile"`
				}
				if p.Name == "stack_task_context" || p.Name == "workspace_info" {
					var empty struct{}
					if len(p.Arguments) != 0 && (string(bytes.TrimSpace(p.Arguments)) == "null" || strictJSON(p.Arguments, &empty) != nil) {
						rpcError(w, q.ID, -32602, "tool takes no arguments")
						return
					}
				} else {
					if strictJSON(p.Arguments, &a) != nil {
						rpcError(w, q.ID, -32602, "one profile required")
						return
					}
					found := false
					for _, id := range devkit.RegistryProfileIDs() {
						if id == a.Profile {
							found = true
							break
						}
					}
					if !found {
						rpcError(w, q.ID, -32602, "unknown registry profile")
						return
					}
				}
				v, e := c.WorkspaceToolContext(r.Context(), token, p.Name, a.Profile, "")
				send(mcpMetadataResult(r, v, e, "Context unavailable; check active grant and limits."))
				return
			}
			var a struct {
				Path    string  `json:"path"`
				Content *string `json:"content,omitempty"`
			}
			if strictJSON(p.Arguments, &a) != nil || a.Path == "" || (p.Name == "write_result" && a.Content == nil) || (p.Name != "write_result" && a.Content != nil) {
				rpcError(w, q.ID, -32602, "invalid tool arguments")
				return
			}
			if p.Name != "list_files" && p.Name != "read_text" && p.Name != "write_result" {
				rpcError(w, q.ID, -32602, "unknown tool")
				return
			}
			content := ""
			if a.Content != nil {
				content = *a.Content
			}
			result, e := c.WorkspaceTool(token, p.Name, a.Path, content)
			// Do not leak absolute host paths or internal error details to the agent.
			out := ""
			var ref *agp.ObjectRef
			if e != nil {
				out = "Workspace operation refused or failed; check grant, relative path, limits and file permissions. A failed write is not a confirmed publication; inspect the project before repeating."
			} else {
				switch v := result.(type) {
				case agp.TextSnapshot:
					out = v.Text
					ref = &v.Ref
				case string:
					out = v
				default:
					raw, _ := json.Marshal(v)
					out = string(raw)
				}
			}
			response := map[string]any{"content": []map[string]string{{"type": "text", "text": out}}, "isError": e != nil}
			// Preserve legacy text-only behavior; modern peers can consume the
			// source descriptor. The receiver must verify it independently.
			if ref != nil && (r.Header.Get("MCP-Protocol-Version") == "2025-06-18" || r.Header.Get("MCP-Protocol-Version") == "2025-11-25") {
				response["structuredContent"] = map[string]any{"data_ref": legacyDataRef(*ref, out)}
			}
			send(response)
		default:
			rpcError(w, q.ID, -32601, "method not found")
		}
	}
}
func mcpVersion(v string) bool { return v == "2025-03-26" || v == "2025-06-18" || v == "2025-11-25" }
func strictJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	var extra any
	if e := d.Decode(&extra); e != io.EOF {
		return core.ErrInput
	}
	return nil
}
func rpcError(w http.ResponseWriter, id json.RawMessage, code int, message string) {
	jsonOut(w, 200, map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}})
}
func workspaceTools(writable bool) []map[string]any {
	tool := func(name, description string, write bool) map[string]any {
		props := map[string]any{"path": map[string]string{"type": "string"}}
		required := []string{"path"}
		if write {
			props["content"] = map[string]string{"type": "string"}
			required = append(required, "content")
		}
		return map[string]any{"name": name, "description": description, "inputSchema": map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}, "annotations": map[string]bool{"readOnlyHint": !write, "destructiveHint": false, "idempotentHint": !write, "openWorldHint": false}}
	}
	out := []map[string]any{{"name": "workspace_info", "description": "Read mandatory Gateway storage policy and designated output directory for the active grant. No arguments. Use file tools, not direct filesystem access.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}, "annotations": map[string]bool{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false}}, {"name": "stack_task_context", "description": "Read the current granted task’s bounded user technology choices and advisory combined profiles. No arguments; no task/project selector, writes, installation or activation.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}, "annotations": map[string]bool{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false}}, {"name": "stack_recommendations", "description": "Read one advisory technology profile, declared DevKit availability and the current task context. Explicit user choices take precedence; no installation, activation, project modification or execution of SDK tools.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"profile": map[string]any{"type": "string", "enum": devkit.RegistryProfileIDs()}}, "required": []string{"profile"}, "additionalProperties": false}, "annotations": map[string]bool{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false}}, tool("list_files", "List visible files in the granted project; path '.' lists the root. @managed lists imported attachments and results when configured. No project selector.", false), tool("read_text", "Read UTF-8 project text, at most 16 KiB, by relative path.", false)}
	if writable {
		out = append(out, tool("write_result", "Create a new UTF-8 result in the Gateway-designated task directory; path is a single filename. Requires explicit write grant; never overwrite. Max 64 KiB.", true))
	}
	return out
}

// The public MCP v1 descriptor remains compatible with existing clients.
// SHA-256 is calculated only at this external compatibility boundary.
func legacyDataRef(r agp.ObjectRef, text string) map[string]any {
	h := sha256.Sum256([]byte(text))
	return map[string]any{"version": 1, "uri": r.URI, "format": r.Format, "schema_ref": r.SchemaRef, "layout": r.Layout, "size": r.Size, "generation_sha256": hex.EncodeToString(h[:]), "source_crc32c": r.CRC32C, "read_only": r.ReadOnly}
}

func modelRouteSnapshot(c *core.Core) map[string]any {
	return map[string]any{"schema_version": 1, "scope": "configured_public_routes", "routes": c.ModelRoutes()}
}
func modelRouteTool() map[string]any {
	return map[string]any{"name": "model_routes", "description": "Read configured public model aliases, target IDs, local API endpoints, provider role and last observed catalog state. Does not verify loaded model or native runtime. No arguments.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}, "annotations": map[string]bool{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}}
}
