package service

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/config"
	"aigateway/internal/workspace"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLifecycleOwnsCheckpoint(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "gateway.cfg")
	if e := os.WriteFile(p, []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	addr := l.Addr().String()
	l.Close()
	cfg := config.Runtime{Config: config.Config{Listen: addr, TimeoutSeconds: 5, Unsloth: config.Endpoint{BaseURL: "http://127.0.0.1:8888/v1", Model: "llm"}, Hermes: config.Endpoint{BaseURL: "http://127.0.0.1:8642/v1", Model: "agent"}, InferenceModels: []string{"llm"}}, UIKey: "test-ui", InferenceKey: "test-infer", UnslothKey: "u", HermesKey: "h"}
	s, e := Open(p, cfg)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	if second, _, e := checkpoint.Open(filepath.Join(dir, "gateway-state")); e == nil {
		second.Close()
		t.Fatal("lock not held")
	}
	client := &http.Client{Timeout: time.Second}
	req, _ := http.NewRequest("GET", fmt.Sprintf("http://%s/v1/models", addr), nil)
	req.Header.Set("Authorization", "Bearer test-ui")
	resp, e := client.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode)
	}
	cancel()
	select {
	case e := <-done:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("server failed to stop")
	}
	reopen, dirty, e := checkpoint.Open(filepath.Join(dir, "gateway-state"))
	if e != nil || !dirty {
		t.Fatalf("checkpoint not retained: %v %v", dirty, e)
	}
	reopen.Close()
}

func TestUnusedInstallationDoesNotWriteState(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "gateway.cfg")
	if err := os.WriteFile(p, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	models, err := ListModels(p)
	if err != nil || len(models.Catalog.Models) != 0 {
		t.Fatal(models, err)
	}
	runtimes, err := ListRuntimes(p)
	if err != nil || len(runtimes.Catalog.Runtimes) != 0 {
		t.Fatal(runtimes, err)
	}
	projects, err := OfflineProjects(p, workspace.Command{Op: workspace.CatalogView})
	if err != nil || len(projects.Catalog.Projects) != 0 {
		t.Fatal(projects, err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	cfg := config.Runtime{Config: config.Config{Listen: l.Addr().String()}}
	if s, err := Open(p, cfg); err == nil {
		s.listener.Close()
		s.store.Close()
		t.Fatal("occupied port accepted")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "gateway.cfg" {
		t.Fatalf("expected only the existing config: %v, %v", entries, err)
	}
}

func TestWorkspaceMetadataAuthorization(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "app")
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(dir, "gateway.cfg")
	if e := os.WriteFile(p, []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	project := filepath.Join(base, "private-project")
	if _, e := OfflineProjects(p, workspace.Command{Op: workspace.CreateProject, Name: "Проект", Path: project}); e != nil {
		t.Fatal(e)
	}
	cfg := config.Runtime{Config: config.Config{Listen: "127.0.0.1:0", TimeoutSeconds: 5, Unsloth: config.Endpoint{Model: "llm"}, Hermes: config.Endpoint{Model: "agent"}, InferenceModels: []string{"llm"}}, UIKey: "test-ui", InferenceKey: "test-infer"}
	s, e := Open(p, cfg)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	defer func() {
		cancel()
		if e := <-done; e != nil {
			t.Error(e)
		}
	}()
	client := &http.Client{Timeout: time.Second}
	url := "http://" + s.listener.Addr().String() + "/v1/gateway/projects"
	for _, x := range []struct {
		key  string
		code int
	}{{"test-ui", 200}, {"test-infer", 401}, {"", 401}} {
		req, _ := http.NewRequest("GET", url, nil)
		req.Header.Set("Authorization", "Bearer "+x.key)
		resp, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(resp.Body)
		resp.Body.Close()
		if e != nil || resp.StatusCode != x.code {
			t.Fatal(resp.StatusCode, e)
		}
		if x.code == 200 && (!strings.Contains(string(b), "Проект") || strings.Contains(string(b), project) || strings.Contains(string(b), "private-project")) {
			t.Fatal(string(b))
		}
	}
}

func TestCorruptWorkspaceDoesNotDisableChatRoutes(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "gateway.cfg")
	if e := os.WriteFile(p, []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	state := filepath.Join(dir, "gateway-state")
	if e := os.Mkdir(state, 0700); e != nil {
		t.Fatal(e)
	}
	corrupt := filepath.Join(state, "projects.json")
	if e := os.WriteFile(corrupt, []byte("invalid"), 0600); e != nil {
		t.Fatal(e)
	}
	cfg := config.Runtime{Config: config.Config{Listen: "127.0.0.1:0", TimeoutSeconds: 5, Unsloth: config.Endpoint{Model: "llm"}, Hermes: config.Endpoint{Model: "agent"}, InferenceModels: []string{"llm"}}, UIKey: "test-ui", InferenceKey: "test-infer"}
	s, e := Open(p, cfg)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	defer func() {
		cancel()
		if e := <-done; e != nil {
			t.Error(e)
		}
	}()
	client := &http.Client{Timeout: time.Second}
	base := "http://" + s.listener.Addr().String() + "/v1"
	for _, x := range []struct {
		path string
		code int
	}{{"/models", 200}, {"/gateway/projects", 503}} {
		req, _ := http.NewRequest("GET", base+x.path, nil)
		req.Header.Set("Authorization", "Bearer test-ui")
		res, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		res.Body.Close()
		if res.StatusCode != x.code {
			t.Fatal(x.path, res.StatusCode)
		}
	}
	b, e := os.ReadFile(corrupt)
	if e != nil || string(b) != "invalid" {
		t.Fatal("catalog altered", e)
	}
}

func TestBoundedListenerCapacityAndClose(t *testing.T) {
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	b := newBoundedListener(l, 1)
	defer b.Close()
	d, e := net.Dial("tcp", l.Addr().String())
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	first, e := b.Accept()
	if e != nil {
		t.Fatal(e)
	}
	defer first.Close()
	d2, e := net.Dial("tcp", l.Addr().String())
	if e != nil {
		t.Fatal(e)
	}
	defer d2.Close()
	accepted := make(chan net.Conn, 1)
	errs := make(chan error, 1)
	go func() {
		c, e := b.Accept()
		if e != nil {
			errs <- e
			return
		}
		accepted <- c
	}()
	select {
	case c := <-accepted:
		c.Close()
		t.Fatal("accepted beyond budget")
	case e := <-errs:
		t.Fatal(e)
	case <-time.After(30 * time.Millisecond):
	}
	first.Close()
	var second net.Conn
	select {
	case second = <-accepted:
	case e := <-errs:
		t.Fatal(e)
	case <-time.After(time.Second):
		t.Fatal("slot not released")
	}
	defer second.Close()
	go func() {
		c, e := b.Accept()
		if c != nil {
			c.Close()
		}
		errs <- e
	}()
	b.Close()
	select {
	case e := <-errs:
		if e == nil {
			t.Fatal("closed listener accepted")
		}
	case <-time.After(time.Second):
		t.Fatal("close did not unblock accept")
	}
}

func TestShutdownDoesNotWaitForIncompleteHeaders(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "gateway.cfg")
	if e := os.WriteFile(p, []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	cfg := config.Runtime{Config: config.Config{Listen: "127.0.0.1:0", TimeoutSeconds: 5, Unsloth: config.Endpoint{Model: "llm"}, Hermes: config.Endpoint{Model: "agent"}, InferenceModels: []string{"llm"}}, UIKey: "test-ui", InferenceKey: "test-infer"}
	s, e := Open(p, cfg)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	conn, e := net.Dial("tcp", s.listener.Addr().String())
	if e != nil {
		t.Fatal(e)
	}
	defer conn.Close()
	if _, e = io.WriteString(conn, "GET /v1/models HTTP/1.1\r\n"); e != nil {
		t.Fatal(e)
	}
	// The server might not yet have accepted the socket. Either way shutdown
	// must not spend the grace period on a request that was never admitted.
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case e := <-done:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown waited for incomplete headers")
	}
}
