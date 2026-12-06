package devkit

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
)

// MCP defaults to read-only inventory. Build requires an operator-bound project.
// No arbitrary shell, install or client-controlled project paths.
func MCP(input io.Reader, output io.Writer, root string) error {
	return mcp(input, output, root, "", false, false, false)
}

func MCPProject(input io.Reader, output io.Writer, root, project string) error {
	return mcp(input, output, root, project, project != "", false, false)
}
func MCPAnalyze(input io.Reader, output io.Writer, root, project string) error {
	return mcp(input, output, root, project, false, false, false)
}
func MCPWeb(input io.Reader, output io.Writer, root, project string) error {
	return mcp(input, output, root, project, false, true, false)
}
func MCPCheck(input io.Reader, output io.Writer, root, project string) error {
	return mcp(input, output, root, project, false, false, true)
}

func mcp(input io.Reader, output io.Writer, root, project string, build, web, check bool) error {
	stopResearch := startResearch(root)
	defer stopResearch()
	sc := bufio.NewScanner(input)
	sc.Buffer(make([]byte, 4096), 65536)
	enc := json.NewEncoder(output)
	initialized, ready := false, false
	var negotiated string
	for sc.Scan() {
		line := sc.Bytes()
		var q struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Method  string          `json:"method"`
			Params  json.RawMessage `json:"params"`
		}
		if e := json.Unmarshal(line, &q); e != nil || q.JSONRPC != "2.0" || q.Method == "" {
			if e = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32600, "message": "Invalid request"}}); e != nil {
				return e
			}
			continue
		}
		if len(q.ID) == 0 {
			if q.Method == "notifications/initialized" && initialized {
				ready = true
			}
			continue
		}
		if q.ID[0] != '"' && (q.ID[0] < '0' || q.ID[0] > '9') && q.ID[0] != '-' {
			return fmt.Errorf("invalid MCP request id")
		}
		resp := map[string]any{"jsonrpc": "2.0", "id": q.ID}
		fail := func(code int, msg string) { resp["error"] = map[string]any{"code": code, "message": msg} }
		switch q.Method {
		case "initialize":
			if initialized {
				fail(-32600, "Already initialized")
				break
			}
			var p struct {
				Protocol string `json:"protocolVersion"`
			}
			if json.Unmarshal(q.Params, &p) != nil || p.Protocol == "" {
				fail(-32602, "Protocol version required")
				break
			}
			initialized = true
			protocol := p.Protocol
			switch protocol {
			case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
			default:
				protocol = "2025-11-25"
			}
			negotiated = protocol
			resp["result"] = map[string]any{"protocolVersion": protocol, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "AI DevKit", "version": Version}, "instructions": "For software development questions, use devkit_stack_profile for the approved stack combination and current declared availability, devkit_analyze for the approved project when available, or devkit_profile_advice for an explicit profile and devkit_recommendations for general advice. Explain only applicable conditional recommendations and their limitations. Do not change project technology or install anything based on advice alone."}
		case "ping":
			resp["result"] = map[string]any{}
		case "tools/list":
			if !ready {
				fail(-32000, "Initialize first")
				break
			}
			schema := map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}
			tool := func(name, desc string, readOnly bool) map[string]any {
				return map[string]any{"name": name, "description": desc, "inputSchema": schema, "annotations": map[string]any{"readOnlyHint": readOnly, "destructiveHint": false, "openWorldHint": false}}
			}
			tools := []any{tool("devkit_inventory", "List declared installed SDK components and versions; no execution or verification.", true), tool("devkit_stack", "List the curated development stack, profiles and installed or missing packs; no installation.", true), tool("devkit_recommendations", "Read curated engineering recommendations; conditional advice only, no execution.", true), tool("devkit_research_status", "Read publication refresh status and counts, never untrusted article text.", true)}
			ids := make([]string, 0, len(profiles))
			for _, p := range profiles {
				ids = append(ids, p.ID)
			}
			profileTool := tool("devkit_profile_advice", "Read conditional engineering advice for one explicit profile from devkit_stack; no project access or execution.", true)
			profileTool["inputSchema"] = map[string]any{"type": "object", "properties": map[string]any{"profile": map[string]any{"type": "string", "enum": ids}}, "required": []string{"profile"}, "additionalProperties": false}
			tools = append(tools, profileTool)
			targetTool := tool("devkit_stack_profile", "Read one approved technology combination and its declared availability; never install or activate packages.", true)
			targetTool["inputSchema"] = map[string]any{"type": "object", "properties": map[string]any{"profile": map[string]any{"type": "string", "enum": RegistryProfileIDs()}}, "required": []string{"profile"}, "additionalProperties": false}
			tools = append(tools, targetTool, tool("devkit_stack_registry", "Read approved target registry and declared availability; no execution.", true))
			if project != "" {
				tools = append(tools, tool("devkit_analyze", "Inspect bounded root project manifests and propose existing technology profiles; no execution or modification.", true))
			}
			if build {
				tools = append(tools, tool("devkit_go_build", "Build the operator-selected Go main package offline for Windows x64. Does not run the result. No arguments. May take up to 3 minutes; uses a retained build workspace.", false))
			}
			if check {
				tools = append(tools, tool("devkit_ts_check", "Type-check the operator-selected project with its tsconfig.json using local Node and TypeScript. No emit or npm scripts.", false))
			}
			if web {
				tools = append(tools, tool("devkit_web_package", "Package the operator-selected finished static website as Website.zip. No deployment, server or script execution. Uses a retained workspace.", false))
			}
			resp["result"] = map[string]any{"tools": tools}
		case "tools/call":
			if !ready {
				fail(-32000, "Initialize first")
				break
			}
			var p struct {
				Name string          `json:"name"`
				Args json.RawMessage `json:"arguments"`
			}
			if json.Unmarshal(q.Params, &p) != nil || !(p.Name == "devkit_inventory" || p.Name == "devkit_stack_registry" || p.Name == "devkit_stack_profile" || p.Name == "devkit_stack" || p.Name == "devkit_recommendations" || p.Name == "devkit_research_status" || p.Name == "devkit_profile_advice" || (p.Name == "devkit_analyze" && project != "") || (p.Name == "devkit_go_build" && build) || (p.Name == "devkit_web_package" && web) || (p.Name == "devkit_ts_check" && check)) {
				fail(-32602, "Unknown tool")
				break
			}
			var profile string
			if p.Name == "devkit_profile_advice" || p.Name == "devkit_stack_profile" {
				var a struct {
					Profile string `json:"profile"`
				}
				if decodeStrict(p.Args, &a) != nil {
					fail(-32602, "One profile required")
					break
				}
				if p.Name == "devkit_stack_profile" {
					for _, id := range RegistryProfileIDs() {
						if id == a.Profile {
							profile = id
							break
						}
					}
				} else {
					for _, q := range profiles {
						if q.ID == a.Profile {
							profile = a.Profile
							break
						}
					}
				}
				if profile == "" {
					fail(-32602, "Unknown profile")
					break
				}
			} else if len(p.Args) > 0 {
				var a map[string]any
				if json.Unmarshal(p.Args, &a) != nil || a == nil || len(a) != 0 {
					fail(-32602, "No arguments allowed")
					break
				}
			}
			var result any
			var e error
			switch p.Name {
			case "devkit_go_build":
				result, e = Build(root, project)
			case "devkit_ts_check":
				result, e = CheckTypeScript(root, project)
			case "devkit_web_package":
				result, e = PackageWeb(context.Background(), root, project)
			case "devkit_stack_registry", "devkit_stack_profile":
				inv, err := Inventory(root)
				if err != nil {
					e = err
					break
				}
				rr, err := CompareRegistry(root, &inv)
				if err != nil {
					e = err
					break
				}
				if p.Name == "devkit_stack_profile" {
					result, e = SelectRegistryProfile(rr, profile)
				} else {
					result = rr
				}
			case "devkit_stack":
				result, e = Stack(root)
			case "devkit_recommendations":
				if project != "" {
					var r ProjectReport
					r, e = Analyze(root, project)
					if e == nil {
						result, e = Recommendations(root, r.Candidates)
					}
				} else {
					result, e = Recommendations(root, nil)
				}
			case "devkit_research_status":
				result, e = ResearchStatus(root)
			case "devkit_profile_advice":
				result, e = Recommendations(root, []string{profile})
			case "devkit_analyze":
				result, e = Analyze(root, project)
			default:
				r, er := Inventory(root)
				r.ExecutionEnabled = build || web || check
				result, e = r, er
			}
			body := map[string]any{"report": result}
			if e != nil {
				body["error"] = e.Error()
			}
			b, marshalErr := json.Marshal(body)
			if marshalErr != nil {
				return marshalErr
			}
			reply := map[string]any{"content": []any{map[string]any{"type": "text", "text": string(b)}}, "isError": e != nil}
			if e == nil && (p.Name == "devkit_stack_registry" || p.Name == "devkit_stack_profile") && (negotiated == "2025-06-18" || negotiated == "2025-11-25") {
				reply["structuredContent"] = body
			}
			resp["result"] = reply
		default:
			fail(-32601, "Method not found")
		}
		if e := enc.Encode(resp); e != nil {
			return e
		}
	}
	return sc.Err()
}
