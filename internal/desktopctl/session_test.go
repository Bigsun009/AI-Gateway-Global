package desktopctl

import (
	"aigateway/internal/agp"
	"aigateway/internal/config"
	"aigateway/internal/devkit"
	"aigateway/internal/workspace"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDevKitCheckReportAndProgress(t *testing.T) {
	left, right := net.Pipe()
	defer left.Close()
	defer right.Close()
	client := NewClient(left, agp.New(left, left))
	want := devkit.CheckReport{
		Root: "/DevKit", Passed: false,
		Criteria:   []devkit.Criterion{{ID: "component_integrity", Status: "fail", Message: "изменён файл SDK"}},
		Workflows:  []devkit.Criterion{{ID: "go_build", Status: "unavailable", Message: "проверка не прошла"}},
		Components: []devkit.ComponentCheck{{ID: "go", Version: "1.27.4", Active: true, Issue: "digest mismatch"}},
	}
	done := make(chan error, 1)
	go func() {
		defer right.Close()
		wire := agp.New(right, right)
		f, err := wire.Read()
		if err != nil {
			done <- err
			return
		}
		d := agp.Decode(f.Payload)
		if d.U32() != opDevKitCheck || d.End() != nil {
			done <- fmt.Errorf("unexpected DevKit check request")
			return
		}
		var progress agp.Encoder
		progress.PutU32(3)
		progress.PutU32(25)
		progress.PutString("go")
		update, _ := progress.Bytes()
		if err := wire.Write(agp.Frame{Kind: agp.Progress, Operation: f.Operation, Payload: update}); err != nil {
			done <- err
			return
		}
		var report, result agp.Encoder
		putDevKitCheck(&report, want)
		raw, _ := report.Bytes()
		result.PutString("")
		result.PutBytes(raw)
		payload, _ := result.Bytes()
		done <- wire.Write(agp.Frame{Kind: agp.Result, Operation: f.Operation, Payload: payload})
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	progressOK := false
	got, err := client.CheckDevKit(ctx, func(done, total int, id string) {
		progressOK = done == 3 && total == 25 && id == "go"
	})
	if err != nil || !progressOK || !reflect.DeepEqual(got, want) {
		t.Fatalf("check: %+v, progress=%t, %v", got, progressOK, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestMain(m *testing.M) {
	// Real child process used by the supervisor test. It is not a GUI simulator
	// in the application, only a test binary with the same AGP contract.
	if len(os.Args) == 2 && os.Args[1] == "--gui" {
		c, e := Connect(os.Stdin)
		if e != nil {
			os.Exit(31)
		}
		v, e := c.Status()
		if e != nil || !v.Running {
			os.Exit(32)
		}
		if !v.Show {
			if !v.State.UIActive {
				os.Exit(33)
			}
			os.Exit(77)
		}
		if v.State.UIActive || v.State.Uncertain {
			os.Exit(34)
		}
		if e = c.Exit(); e != nil {
			os.Exit(35)
		}
		c.Close()
		os.Exit(0)
	}
	os.Exit(m.Run())
}
func freePort(t *testing.T) string {
	t.Helper()
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	a := l.Addr().String()
	l.Close()
	return a
}
func setup(t *testing.T, u, h string) (*Owner, config.Runtime, []byte) {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "gateway.cfg")
	c := config.Config{Version: 1, Listen: freePort(t), UIKeyEnv: "TEST_GUI_UI", InferenceKeyEnv: "TEST_GUI_INFER", Unsloth: config.Endpoint{BaseURL: u + "/v1", Model: "model", KeyEnv: "TEST_GUI_U"}, Hermes: config.Endpoint{BaseURL: h + "/v1", Model: "agent", KeyEnv: "TEST_GUI_H"}, InferenceModels: []string{"model"}, TimeoutSeconds: 20}
	for _, k := range []string{c.UIKeyEnv, c.InferenceKeyEnv, c.Unsloth.KeyEnv, c.Hermes.KeyEnv} {
		t.Setenv(k, k+"-long-test-key-123456789")
	}
	b, e := json.Marshal(c)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(p, b, 0600); e != nil {
		t.Fatal(e)
	}
	r, e := config.Resolve(c)
	if e != nil {
		t.Fatal(e)
	}
	o := NewOwner(p)
	t.Cleanup(func() {
		if e := o.Shutdown(); e != nil {
			t.Log(e)
		}
	})
	return o, r, b
}
func peer(t *testing.T, o *Owner) (*Client, <-chan bool) {
	t.Helper()
	l, b, cfg, e := agp.Listen()
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	done := make(chan bool, 1)
	go func() {
		conn, ch, e := agp.Accept(ctx, l, b, cfg)
		l.Close()
		if e != nil {
			done <- false
			return
		}
		exit, _ := o.Serve(ctx, conn, ch)
		done <- exit
	}()
	conn, ch, e := agp.Dial(ctx, b)
	if e != nil {
		t.Fatal(e)
	}
	c := NewClient(conn, ch)
	t.Cleanup(c.Close)
	return c, done
}
func models(model string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprintf(w, `{"data":[{"id":%q}]}`, model)
		case "/v1/capabilities":
			fmt.Fprint(w, `{"object":"hermes.api_server.capabilities","platform":"hermes-agent","features":{"chat_completions":true}}`)
		case "/v1/runs/run_test":
			fmt.Fprint(w, `{"object":"hermes.run","run_id":"run_test","status":"completed"}`)
		default:
			w.WriteHeader(404)
		}
	}
}
func TestGUIControlRoundtrip(t *testing.T) {
	u, h := httptest.NewServer(models("model")), httptest.NewServer(models("agent"))
	defer u.Close()
	defer h.Close()
	o, r, raw := setup(t, u.URL, h.URL)
	c, done := peer(t, o)
	f, e := c.Load()
	if e != nil || !f.Exists || !bytes.Equal(f.Raw, raw) || f.Keys[0] != r.UIKey {
		t.Fatal("form", e)
	}
	if v, e := c.Start([]byte("different")); e == nil || v.Running {
		t.Fatal("stale config accepted")
	}
	project := filepath.Join(t.TempDir(), "Проект")
	pr, e := c.Projects(workspace.Command{Op: workspace.CreateProject, Name: "Проект", Path: project})
	if e != nil || len(pr.Catalog.Projects) != 1 {
		t.Fatal(pr, e)
	}
	root := filepath.Join(t.TempDir(), "Файлы чата")
	if e = os.Mkdir(root, 0700); e != nil {
		t.Fatal(e)
	}
	pr, e = c.Projects(workspace.Command{Op: workspace.SetManagedRoot, Path: root})
	if e != nil || pr.Folder != root {
		t.Fatal(pr, e)
	}
	projectID := pr.Catalog.Active
	st, e := c.Start(raw)
	if e != nil || !st.Running || !st.State.Uncertain {
		t.Fatal(st, e)
	}
	if e = c.Recover(); e != nil {
		t.Fatal(e)
	}
	if _, e = c.Start(raw); e == nil {
		t.Fatal("second service accepted")
	}
	// A new GUI must display the configuration actually in use, even if the
	// owner edited the file externally while the API was running.
	if e = os.WriteFile(o.path, []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	f, e = c.Load()
	if e != nil || !bytes.Equal(f.Raw, raw) || f.Keys[0] != r.UIKey {
		t.Fatal("active form drift", e)
	}
	if e = os.WriteFile(o.path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	v, e := c.Inspect(r, false)
	if e != nil || !v.Report.CatalogsReady || v.Counts != [2]int{1, 1} {
		t.Fatal(v, e)
	}
	if _, e = c.Inspect(r, true); e == nil {
		t.Fatal("prepare while serving")
	}
	run, e := c.InspectRun("run_test")
	if e != nil || !run.Terminal {
		t.Fatal(run, e)
	}
	pr, e = c.Projects(workspace.Command{Op: workspace.CatalogView})
	if e != nil || pr.Folder != root {
		t.Fatal(pr, e)
	}
	source := filepath.Join(t.TempDir(), "вложение.txt")
	if e = os.WriteFile(source, []byte("данные"), 0600); e != nil {
		t.Fatal(e)
	}
	pr, e = c.Projects(workspace.Command{Op: workspace.ImportAttachment, ID: projectID, Path: source})
	if e != nil || pr.Text == "" {
		t.Fatal(pr, e)
	}
	imported := pr.Text
	pr, e = c.Projects(workspace.Command{Op: workspace.PreviewFile, ID: projectID, Path: imported})
	if e != nil || pr.Text != "данные" {
		t.Fatal(pr, e)
	}
	pr, e = c.Projects(workspace.Command{Op: workspace.ResolveManagedFolder, ID: projectID})
	if e != nil || pr.Folder != filepath.Join(root, "Projects", projectID) {
		t.Fatal(pr, e)
	}
	token, e := c.Grant(false)
	if e != nil || len(token) != 64 {
		t.Fatal("grant", e)
	}
	st, e = c.Status()
	if e != nil || !st.HasGrant || st.State.Uncertain {
		t.Fatal(st, e)
	}
	if e = c.Revoke(); e != nil {
		t.Fatal(e)
	}
	st, e = c.Status()
	if e != nil || st.HasGrant {
		t.Fatal(st, e)
	}
	if _, e = c.Smoke(context.Background(), "", nil); e == nil {
		t.Fatal("smoke allowed beside API")
	}
	// Malformed command must not change anything and session must remain usable.
	if e = c.short(opStop, func(b *agp.Encoder) { b.PutBool(true) }, nil); e == nil {
		t.Fatal("trailing bytes accepted")
	}
	st, e = c.Status()
	if e != nil || !st.Running {
		t.Fatal(st, e)
	}
	st, e = c.Stop()
	if e != nil || st.Running {
		t.Fatal(st, e)
	}
	pr, e = c.Projects(workspace.Command{Op: workspace.CatalogView})
	if e != nil || len(pr.Catalog.Projects) != 1 || pr.Folder != root {
		t.Fatal(pr, e)
	}
	if e = c.Exit(); e != nil {
		t.Fatal(e)
	}
	select {
	case v := <-done:
		if !v {
			t.Fatal("no explicit exit")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("exit timeout")
	}
}
func TestGUIProcessCrashPreservesActiveRequest(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	u := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			models("model")(w, r)
			return
		}
		close(entered)
		<-release
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"retained"},"finish_reason":"stop"}]}`)
	}))
	defer u.Close()
	h := httptest.NewServer(models("agent"))
	defer h.Close()
	o, r, raw := setup(t, u.URL, h.URL)
	if e := o.Start(raw); e != nil {
		t.Fatal(e)
	}
	if e := o.current().Core.Recover(); e != nil {
		t.Fatal(e)
	}
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	reply := make(chan error, 1)
	go func() {
		q, _ := http.NewRequest("POST", "http://"+r.Listen+"/v1/chat/completions", strings.NewReader(`{"model":"AI Gateway","messages":[{"role":"user","content":"test"}]}`))
		q.Header.Set("Authorization", "Bearer "+r.UIKey)
		q.Header.Set("Content-Type", "application/json")
		res, e := (&http.Client{Timeout: 15 * time.Second}).Do(q)
		if e == nil {
			b, er := io.ReadAll(res.Body)
			res.Body.Close()
			if er != nil || res.StatusCode != 200 || !strings.Contains(string(b), "retained") {
				e = fmt.Errorf("HTTP result %d: %s (%v)", res.StatusCode, b, er)
			}
		}
		reply <- e
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("request not admitted")
	}
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var show atomic.Bool
	o.Show = show.Load
	exit, e := o.RunGeneration(ctx, exe)
	if exit || e == nil || !strings.Contains(e.Error(), "77") {
		t.Fatalf("unexpected GUI exit: %v %v", exit, e)
	}
	if st := o.Status(); !st.Running || !st.State.UIActive || st.State.Uncertain {
		t.Fatal(st)
	}
	close(release)
	released = true
	if e = <-reply; e != nil {
		t.Fatal(e)
	}
	deadline := time.Now().Add(2 * time.Second)
	for o.Status().State.UIActive && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if st := o.Status(); !st.Running || st.State.UIActive || st.State.Uncertain {
		t.Fatal(st)
	}
	show.Store(true)
	exit, e = o.RunGeneration(ctx, exe)
	if e != nil || !exit || o.Status().Running {
		t.Fatal(exit, e, o.Status())
	}
}
func TestGUICancelAndReconnect(t *testing.T) {
	entered := make(chan struct{}, 2)
	u := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { entered <- struct{}{}; <-r.Context().Done() }))
	defer u.Close()
	h := httptest.NewServer(models("agent"))
	defer h.Close()
	o, r, _ := setup(t, u.URL, h.URL)
	c, done := peer(t, o)
	q, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- c.call(q, opInspect, func(e *agp.Encoder) { e.PutBool(false); putRuntime(e, r) }, func(d *agp.Decoder) { _ = getInspectionView(d) }, nil)
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("inspection not reached")
	}
	cancel()
	select {
	case e := <-result:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel timeout")
	}
	if _, e := c.Status(); e != nil {
		t.Fatal("session unusable", e)
	}
	c.Close()
	select {
	case exit := <-done:
		if exit {
			t.Fatal("disconnect became explicit shutdown")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("disconnect timeout")
	}
	c2, done2 := peer(t, o)
	if st, e := c2.Status(); e != nil || st.Running {
		t.Fatal(st, e)
	}
	if e := c2.Exit(); e != nil {
		t.Fatal(e)
	}
	if !<-done2 {
		t.Fatal("exit missing")
	}
}
func TestGUIInspectionBoundedProjection(t *testing.T) {
	u := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		v := make([]map[string]string, 4096)
		for i := range v {
			v[i] = map[string]string{"id": fmt.Sprintf("%04d-%s", i, strings.Repeat("a", 200))}
		}
		v[4095]["id"] = "model"
		json.NewEncoder(w).Encode(map[string]any{"data": v})
	}))
	defer u.Close()
	h := httptest.NewServer(models("agent"))
	defer h.Close()
	o, r, _ := setup(t, u.URL, h.URL)
	c, done := peer(t, o)
	v, e := c.Inspect(r, true)
	if e != nil || !v.Report.CatalogsReady || v.Counts[0] != 4096 || len(v.Report.Unsloth.Models) != 80 || v.Prepared == nil {
		t.Fatal("projection/prepare", v.Counts, len(v.Report.Unsloth.Models), v.PrepareIssue, e)
	}
	if e = c.Exit(); e != nil {
		t.Fatal(e)
	}
	if !<-done {
		t.Fatal("exit missing")
	}
}
