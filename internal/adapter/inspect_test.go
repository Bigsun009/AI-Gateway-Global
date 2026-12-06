package adapter

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
		code             int
	}{
		{"available", `{"object":"hermes.api_server.capabilities","platform":"hermes-agent","features":{"run_status":true,"run_stop":false,"new_feature":{"v":1}}}`, "available", 200},
		{"legacy", "{}", "unsupported", 404}, {"unauthorized", "{}", "unauthorized", 401},
		{"wrong identity", `{"object":"other","platform":"hermes-agent","features":{}}`, "invalid", 200},
		{"wrong flag", `{"object":"hermes.api_server.capabilities","platform":"hermes-agent","features":{"run_status":"true"}}`, "invalid", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/v1/capabilities" || r.Header.Get("Authorization") != "Bearer test" {
					t.Error("unexpected request")
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.code)
				fmt.Fprint(w, tc.body)
			}))
			defer s.Close()
			v := New(s.URL+"/v1", "test").HermesCapabilities(context.Background())
			if v.State != tc.want {
				t.Fatal(v)
			}
			if tc.want == "available" {
				if !v.Features["run_status"] || v.Features["run_stop"] || len(v.Features) != 2 {
					t.Fatal(v)
				}
			}
		})
	}
}
func TestRunStatus(t *testing.T) {
	calls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		id := r.URL.Path[len("/v1/runs/"):]
		status := id[4:]
		fmt.Fprintf(w, `{"object":"hermes.run","run_id":%q,"status":%q,"output":"not returned"}`, id, status)
	}))
	defer s.Close()
	c := New(s.URL+"/v1", "test")
	for _, tc := range []struct {
		status   string
		terminal bool
	}{{"completed", true}, {"cancelled", true}, {"failed", true}, {"interrupted", true}, {"unknown", false}, {"stopping", false}, {"future", false}} {
		v, err := c.HermesRun(context.Background(), "run_"+tc.status)
		if err != nil || v.Terminal != tc.terminal {
			t.Fatal(v, err)
		}
		if tc.status == "future" && v.Status != "unknown" {
			t.Fatal(v)
		}
	}
	for _, id := range []string{"../x", "run_../x", "run_a?x", "run_a%2f", "run_"} {
		if _, err := c.HermesRun(context.Background(), id); err == nil {
			t.Fatal(id)
		}
	}
	if calls != 7 {
		t.Fatal(calls)
	}
}
