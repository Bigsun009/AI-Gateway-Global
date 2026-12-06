package mcpclient

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSessionListsAndCallsAdvertisedTool(t *testing.T) {
	methods := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer local-fixture" {
			t.Error("authorization header missing")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodDelete {
			methods <- "DELETE"
			if r.Header.Get("MCP-Session-Id") != "test-session" || r.Header.Get("MCP-Protocol-Version") != "2025-06-18" {
				t.Error("invalid session termination")
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		var req struct {
			Method string `json:"method"`
			ID     int    `json:"id"`
			Params struct {
				Cursor    string            `json:"cursor"`
				Name      string            `json:"name"`
				Arguments map[string]string `json:"arguments"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		methods <- req.Method
		if req.Method != "initialize" && (r.Header.Get("MCP-Session-Id") != "test-session" || r.Header.Get("MCP-Protocol-Version") != "2025-06-18") {
			t.Error("invalid session headers")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		reply := func(result string) { fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":%s}`, req.ID, result) }
		switch req.Method {
		case "initialize":
			w.Header().Set("MCP-Session-Id", "test-session")
			reply(`{"protocolVersion":"2025-06-18","capabilities":{"tools":{}}}`)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			if req.Params.Cursor == "" {
				reply(`{"tools":[{"name":"unrelated"}],"nextCursor":"page-two"}`)
			} else if req.Params.Cursor == "page-two" {
				reply(`{"tools":[{"name":"read_fixture","inputSchema":{"type":"object"}}]}`)
			} else {
				t.Error("wrong cursor")
				w.WriteHeader(http.StatusBadRequest)
			}
		case "tools/call":
			if req.Params.Name != "read_fixture" || req.Params.Arguments["key"] != "fixture" {
				t.Error("wrong tool call")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			fmt.Fprint(w, ": keepalive\r\n\r\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/message\"}\r\n\r\n")
			fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%d,\r\ndata: \"result\":{\"content\":[{\"type\":\"text\",\"text\":\"fixture-value\"}]}}\r\n\r\n", req.ID)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		default:
			t.Error("unexpected request")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	got, toolError, err := Run(t.Context(), server.URL, "local-fixture", "read_fixture", json.RawMessage(`{"key":"fixture"}`))
	if err != nil || toolError || !strings.Contains(string(got), "fixture-value") {
		t.Fatalf("got %s, toolError=%v, err=%v", got, toolError, err)
	}
	for _, want := range []string{"initialize", "notifications/initialized", "tools/list", "tools/list", "tools/call", "DELETE"} {
		select {
		case got := <-methods:
			if got != want {
				t.Fatalf("called %s, wanted %s", got, want)
			}
		default:
			t.Fatalf("missing %s", want)
		}
	}
}

func TestRejectsRedirectAndInvalidInputs(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("followed redirect")
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer source.Close()
	for _, tc := range []struct {
		url, tool, args, want string
	}{
		{source.URL, "", "", "HTTP 307"},
		{"http://192.0.2.1/mcp", "", "", "loopback"},
		{"http://localhost/mcp", "", "", "loopback"},
		{source.URL + "?key=secret", "", "", "without credentials"},
		{source.URL, "read", "null", "JSON object"},
		{source.URL, "read", strings.Repeat("x", MaxArguments+1), "64 KiB"},
	} {
		if _, _, err := Run(t.Context(), tc.url, "", tc.tool, json.RawMessage(tc.args)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("wanted %q, got %v", tc.want, err)
		}
	}
}

func TestReplyBoundsAndID(t *testing.T) {
	oversized := strings.Repeat(" ", maxBody+1)
	if _, err := readReply(strings.NewReader(oversized), "application/json", 1); err == nil {
		t.Fatal("accepted oversized response")
	}
	if _, err := readReply(strings.NewReader(`{"jsonrpc":"2.0","id":2,"result":{}}`), "application/json", 1); err == nil {
		t.Fatal("accepted a response with the wrong ID")
	}
}
