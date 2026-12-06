package transport

import (
	"aigateway/internal/config"
	"aigateway/internal/core"
	"aigateway/internal/workspace"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMCPAgentRoundTrip(t *testing.T) {
	testMCPAgentRoundTrip(t, false)
}
func TestMCPManagedAgentRoundTrip(t *testing.T) {
	testMCPAgentRoundTrip(t, true)
}
func testMCPAgentRoundTrip(t *testing.T, managed bool) {
	base := t.TempDir()
	app := filepath.Join(base, "app")
	state := filepath.Join(app, "state")
	if e := os.MkdirAll(state, 0700); e != nil {
		t.Fatal(e)
	}
	cat, e := workspace.Open(state, app)
	if e != nil {
		t.Fatal(e)
	}
	p, e := cat.Create("project", filepath.Join(base, "project"))
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(p.Root, "input", "data.txt"), []byte("local data"), 0600); e != nil {
		t.Fatal(e)
	}
	root := filepath.Join(base, "Managed Files")
	var attachment string
	if managed {
		if e = os.Mkdir(root, 0700); e != nil {
			t.Fatal(e)
		}
		if e = cat.SetManagedRoot(root); e != nil {
			t.Fatal(e)
		}
		file := filepath.Join(base, "attachment.txt")
		if e = os.WriteFile(file, []byte("attachment contents"), 0600); e != nil {
			t.Fatal(e)
		}
		attachment, e = cat.ImportAttachment(p.ID, file)
		if e != nil {
			t.Fatal(e)
		}
	}
	infoCall := `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"workspace_info","arguments":{}}}`
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer listener.Close()
	addr := listener.Addr().String()
	url := "http://" + addr + "/mcp"
	var token string
	client := &http.Client{Timeout: 5 * time.Second}
	call := func(auth, method, body, origin string) (int, string, error) {
		r, e := http.NewRequest(method, url, strings.NewReader(body))
		if e != nil {
			return 0, "", e
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		if strings.Contains(body, `"method":"tools/call"`) {
			r.Header.Set("MCP-Protocol-Version", "2025-11-25")
		}
		r.Header.Set("Authorization", "Bearer "+auth)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		res, e := client.Do(r)
		if e != nil {
			return 0, "", e
		}
		defer res.Body.Close()
		b, e := io.ReadAll(res.Body)
		return res.StatusCode, string(b), e
	}
	read := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_text","arguments":{"path":"input/data.txt"}}}`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code, body, e := call(token, "POST", read, "")
		if e != nil || code != 200 || !strings.Contains(body, "local data") || !strings.Contains(body, `"data_ref"`) || !strings.Contains(body, `"source_crc32c"`) || !strings.Contains(body, `"generation_sha256"`) || strings.Contains(body, `"generation_blake3"`) {
			t.Errorf("callback %d %s %v", code, body, e)
			w.WriteHeader(502)
			return
		}
		code, body, e = call(token, "POST", infoCall, "")
		mode := "legacy_project"
		if managed {
			mode = "managed"
		}
		if e != nil || code != 200 || !strings.Contains(body, `"isError":false`) || !strings.Contains(body, `"mode":"`+mode+`"`) {
			t.Errorf("storage info %d %s %v", code, body, e)
			w.WriteHeader(502)
			return
		}
		if managed {
			if !strings.Contains(body, `"managed_root"`) || !strings.Contains(body, `"results_directory"`) {
				t.Errorf("missing paths: %s", body)
				w.WriteHeader(502)
				return
			}
			req := fmt.Sprintf(`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"read_text","arguments":{"path":%q}}}`, attachment)
			code, body, e = call(token, "POST", req, "")
			if e != nil || code != 200 || !strings.Contains(body, "attachment contents") {
				t.Errorf("attachment %d %s %v", code, body, e)
				w.WriteHeader(502)
				return
			}
		}
		code, body, e = call(token, "POST", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"stack_recommendations","arguments":{"profile":"go-desktop"}}}`, "")
		if e != nil || code != 200 || !strings.Contains(body, `"isError":false`) || !strings.Contains(body, `"structuredContent"`) || !strings.Contains(body, "P03-R1") || !strings.Contains(body, "go-desktop") || !strings.Contains(body, `"profile_conflicts"`) || !strings.Contains(body, `"gio"`) {
			t.Errorf("registry callback %d %s %v", code, body, e)
			w.WriteHeader(502)
			return
		}
		code, body, e = call(token, "POST", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"stack_task_context","arguments":{}}}`, "")
		if e != nil || code != 200 || !strings.Contains(body, `"isError":false`) || !strings.Contains(body, `"go-graphics"`) || !strings.Contains(body, `"rust-native"`) || !strings.Contains(body, `"user_choices"`) {
			t.Errorf("task context %d %s %v", code, body, e)
			w.WriteHeader(502)
			return
		}
		code, body, e = call(token, "POST", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"write_result","arguments":{"path":"report.txt","content":"report"}}}`, "")
		if e != nil || code != 200 || !strings.Contains(body, `"isError":false`) {
			t.Errorf("write %d %s %v", code, body, e)
			w.WriteHeader(502)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()
	cfg := config.Runtime{Config: config.Config{Listen: addr, Hermes: config.Endpoint{BaseURL: upstream.URL + "/v1", Model: "agent"}, TimeoutSeconds: 10}, UIKey: "ui-key", InferenceKey: "infer-key", HermesKey: "hermes-key"}
	c := core.New(cfg)
	c.AttachWorkspace(cat, nil)
	defer c.CloseWorkspaceGrants()
	st, secret, e := c.IssueWorkspaceGrant(true)
	if e != nil {
		t.Fatal(e)
	}
	token = secret
	srv := &http.Server{Handler: Handler(c, cfg)}
	go srv.Serve(listener)
	defer srv.Close()
	check := func(auth, method, body, origin string, status int, want string) {
		t.Helper()
		code, b, e := call(auth, method, body, origin)
		if e != nil || code != status || !strings.Contains(b, want) {
			t.Fatalf("got %d %s %v; wanted %d %s", code, b, e, status, want)
		}
	}
	init := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"mock","version":"1"}}}`
	check(token, "POST", init, "", 200, "2025-11-25")
	check(token, "POST", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, "", 202, "")
	check(token, "POST", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "", 200, "write_result")
	check(token, "POST", read, "", 200, `"isError":true`)
	check(token, "POST", infoCall, "", 200, `"isError":true`)
	check(cfg.UIKey, "POST", infoCall, "", 401, "")
	check(token, "POST", `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"workspace_info","arguments":{"path":"elsewhere"}}}`, "", 200, "-32602")
	adviceCall := `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"stack_recommendations","arguments":{"profile":"go-desktop"}}}`
	check(token, "POST", adviceCall, "", 200, `"isError":true`)
	taskCall := `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"stack_task_context","arguments":{}}}`
	check(token, "POST", taskCall, "", 200, `"isError":true`)
	check(cfg.UIKey, "POST", taskCall, "", 401, "")
	check(token, "POST", `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"stack_task_context","arguments":{"task_id":"other"}}}`, "", 200, "-32602")

	check(cfg.UIKey, "POST", adviceCall, "", 401, "")
	check(token, "POST", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"stack_recommendations","arguments":{"profile":"go-desktop","path":"C:/secret"}}}`, "", 200, "-32602")
	check(cfg.UIKey, "POST", read, "", 401, "")
	check(cfg.InferenceKey, "POST", read, "", 401, "")
	check(token, "POST", read, "https://invalid.example", 403, "")
	check(token, "GET", "", "", 405, "")
	check(token, "POST", `[{"jsonrpc":"2.0","id":1,"method":"ping"}]`, "", 200, "-32600")
	check(token, "POST", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_text","arguments":{"path":"input/data.txt","project":"other"}}}`, "", 200, "-32602")
	req, e := http.NewRequest("POST", "http://"+addr+"/v1/chat/completions", bytes.NewBufferString(`{"model":"gateway-hermes","messages":[{"role":"user","content":"Основной код на Go, используй Gio вместо Fairy, вычисления на Rust"}]}`))
	if e != nil {
		t.Fatal(e)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.UIKey)
	res, e := client.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	var result map[string]any
	e = json.NewDecoder(res.Body).Decode(&result)
	res.Body.Close()
	if e != nil || res.StatusCode != 200 {
		t.Fatal(res.StatusCode, result, e)
	}
	// The service releases the grant at the end of the HTTP handler.
	deadline := time.Now().Add(time.Second)
	for c.AuthorizeWorkspace(token) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	check(token, "POST", read, "", 401, "")
	check(token, "POST", taskCall, "", 401, "")
	check(token, "POST", infoCall, "", 401, "")
	resultPath := filepath.Join(p.Root, "output", "gateway-"+st.ID, "report.txt")
	if managed {
		if _, e = os.Stat(resultPath); !os.IsNotExist(e) {
			t.Fatal("unexpected legacy result", e)
		}
		resultPath = filepath.Join(root, "Projects", p.ID, "Results", "gateway-"+st.ID, "report.txt")
	}
	raw, e := os.ReadFile(resultPath)
	if e != nil || string(raw) != "report" {
		t.Fatal(string(raw), e)
	}
}
