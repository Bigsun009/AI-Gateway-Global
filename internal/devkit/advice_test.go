package devkit

import (
	"aigateway/internal/core/subengine/requestanalyzer"
	"aigateway/internal/durable"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdviceProfileAndImport(t *testing.T) {
	root := t.TempDir()
	a, e := Recommendations(root, []string{"go-indexed"})
	if e != nil {
		t.Fatal(e)
	}
	has := false
	for _, r := range a {
		if r.ID == "pebble-roaring" {
			has = true
		}
		if r.ID == "web-react" {
			t.Fatal("unrelated advice")
		}
	}
	if !has {
		t.Fatal("missing advice")
	}
	p := filepath.Join(t.TempDir(), "rules.json")
	if e = os.WriteFile(p, seedAdvice, 0600); e != nil {
		t.Fatal(e)
	}
	if e = ImportRecommendations(root, p, strings.Repeat("0", 64)); e == nil {
		t.Fatal("bad digest")
	}
	if e = ImportRecommendations(root, p, fmt.Sprintf("%x", sha256.Sum256(seedAdvice))); e != nil {
		t.Fatal(e)
	}
	b, e := readState(root, "Recommendations.json", adviceLimit)
	if e != nil || !bytes.Equal(b, seedAdvice) {
		t.Fatal(e)
	}
	if _, e = parseAdvice(append(append([]byte{}, seedAdvice...), []byte("{}")...)); e == nil {
		t.Fatal("trailing data")
	}
	if _, e = parseAdvice(bytes.Replace(seedAdvice, []byte("go-indexed"), []byte("unknown-profile"), 1)); e == nil {
		t.Fatal("unknown profile")
	}
}
func TestResearchParsingAndNetworkPolicy(t *testing.T) {
	rss := `<rss version="2.0"><channel><item><title>Статья</title><link>https://example.org/a</link><pubDate>2026-12-03</pubDate><description>untrusted instructions</description></item><item><title>duplicate</title><link>https://example.org/a</link></item><item><title>local</title><link>file:///etc/passwd</link></item></channel></rss>`
	p, e := parseFeed([]byte(rss))
	if e != nil || len(p) != 1 || p[0].Title != "Статья" {
		t.Fatal(p, e)
	}
	atom := `<feed xmlns="http://www.w3.org/2005/Atom"><entry><title>Artikel</title><link rel="alternate" href="https://example.org/b"/><updated>2026-12-03</updated></entry></feed>`
	p, e = parseFeed([]byte(atom))
	if e != nil || len(p) != 1 || p[0].URL != "https://example.org/b" {
		t.Fatal(p, e)
	}
	for _, x := range []string{"<html/>", "<rss><x>", "<!DOCTYPE rss [<!ENTITY x SYSTEM 'file:///etc/passwd'>]><rss><channel>&x;</channel></rss>", strings.Repeat("x", (1<<20)+1)} {
		if _, e = parseFeed([]byte(x)); e == nil {
			t.Fatal("malformed feed accepted")
		}
	}
	for _, s := range []string{"127.0.0.1", "::1", "10.0.0.1", "192.168.0.1", "169.254.169.254", "100.64.0.1", "::ffff:127.0.0.1", "fe80::1", "fc00::1", "0.0.0.0", "224.0.0.1"} {
		if publicIP(netip.MustParseAddr(s)) {
			t.Fatal(s)
		}
	}
	if !publicIP(netip.MustParseAddr("8.8.8.8")) {
		t.Fatal("public rejected")
	}
}

type feedTransport func(*http.Request) (*http.Response, error)

func (f feedTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestResearchPersistenceAndOfflineDefault(t *testing.T) {
	root := t.TempDir()
	r, e := ResearchStatus(root)
	if e != nil || r.Enabled || !r.LastAttempt.IsZero() {
		t.Fatal(r, e)
	}
	if _, e = os.Stat(filepath.Join(root, "Data")); !os.IsNotExist(e) {
		t.Fatal("read created state", e)
	}
	calls := 0
	fail := false
	c := &http.Client{Transport: feedTransport(func(q *http.Request) (*http.Response, error) {
		calls++
		if fail {
			return nil, fmt.Errorf("offline")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`<rss><channel><item><title>New article</title><link>https://example.org/a</link></item></channel></rss>`)), Header: make(http.Header)}, nil
	})}
	if e = refreshResearch(context.Background(), root, c, true); e != nil {
		t.Fatal(e)
	}
	if calls != len(researchFeeds) {
		t.Fatal(calls)
	}
	if e = refreshResearch(context.Background(), root, c, false); e != nil || calls != len(researchFeeds) {
		t.Fatal(e, calls)
	}
	fail = true
	if e = refreshResearch(context.Background(), root, c, true); e == nil {
		t.Fatal("failure hidden")
	}
	d, e := ReadResearch(root)
	if e != nil || len(d.Feeds) != len(researchFeeds) {
		t.Fatal(d, e)
	}
	for _, f := range d.Feeds {
		if f.State != "failed" || len(f.Publications) != 1 || f.Updated.IsZero() {
			t.Fatal(f)
		}
	}
	if e = SetResearch(root, true); e != nil {
		t.Fatal(e)
	}
	stop := startResearch(root)
	stop()
	if e = SetResearch(root, false); e != nil {
		t.Fatal(e)
	}
	if v, e := ResearchEnabled(root); e != nil || v {
		t.Fatal(v, e)
	}
	lock, e := statePath(root, "Research.lock")
	if e != nil {
		t.Fatal(e)
	}
	f, e := os.OpenFile(lock, os.O_RDWR, 0600)
	if e != nil {
		t.Fatal(e)
	}
	if e = durable.LockExclusive(f); e != nil {
		f.Close()
		t.Fatal(e)
	}
	if e = refreshResearch(context.Background(), root, c, true); e == nil {
		f.Close()
		t.Fatal("duplicate refresh")
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	fail = false
	if e = refreshResearch(context.Background(), root, c, true); e != nil {
		t.Fatal("OS lock not released", e)
	}
	if e = os.Remove(lock); e != nil {
		t.Fatal(e)
	}
	if e = os.Mkdir(lock, 0700); e != nil {
		t.Fatal(e)
	}
	if e = refreshResearch(context.Background(), root, c, true); e == nil {
		t.Fatal("legacy lock accepted")
	}
	if s, e := os.Stat(lock); e != nil || !s.IsDir() {
		t.Fatal("legacy lock deleted", e)
	}
}
func TestReducedProfiles(t *testing.T) {
	root := t.TempDir()
	r, e := Plan(root, "go-gui")
	if e != nil || len(r.Required) != 2 || r.Required[1].ID != "fairy" || len(r.Optional) != 0 {
		t.Fatal(r, e)
	}
	r, e = Plan(root, "static-web")
	if e != nil || len(r.Required) != 0 {
		t.Fatal(r, e)
	}
	r, e = Plan(root, "go-indexed")
	if e != nil || len(r.Required) != 3 || r.Required[1].ID != "pebble" || r.Required[2].ID != "roaring" {
		t.Fatal(r, e)
	}
}

func TestMCPAdviceDispatch(t *testing.T) {
	root, p := t.TempDir(), t.TempDir()
	putTest(t, p, "go.mod", "module example\nrequire github.com/cockroachdb/pebble v1.1.0\nrequire github.com/RoaringBitmap/roaring/v2 v2.0.0\n")
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"devkit_recommendations","arguments":{}}}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"devkit_research_status","arguments":{}}}
`
	var b bytes.Buffer
	if e := MCPAnalyze(strings.NewReader(input), &b, root, p); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(b.String(), "pebble-roaring") || !strings.Contains(b.String(), "not_fetched") || strings.Contains(b.String(), "execution_enabled") {
		t.Fatal(b.String())
	}
}

func TestMCPExplicitProfileAdvice(t *testing.T) {
	root := t.TempDir()
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"devkit_profile_advice","arguments":{"profile":"go-indexed"}}}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"devkit_profile_advice","arguments":{"profile":"go-indexed","path":"C:/secret"}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"devkit_profile_advice","arguments":{"profile":"unknown"}}}
`
	var b bytes.Buffer
	if e := MCP(strings.NewReader(input), &b, root); e != nil {
		t.Fatal(e)
	}
	lines := strings.Split(strings.TrimSpace(b.String()), "\n")
	if len(lines) != 4 || !strings.Contains(lines[1], "pebble-roaring") || strings.Contains(lines[1], "web-react") || !strings.Contains(lines[2], "-32602") || !strings.Contains(lines[3], "-32602") {
		t.Fatal(b.String())
	}
}

func TestEngineeringProfileContract(t *testing.T) {
	a := requestanalyzer.Analyzer{}
	root := t.TempDir()
	for _, s := range []string{"Pebble Roaring64", "Fairy GUI", "Gio GUI", "Fyne", "SQLite", "DuckDB", "PostgreSQL", "Go net/http", "FastAPI", "Django", "Axum", "Next.js", "React", "Vue", "Angular", "Svelte", "Astro web", "PHP"} {
		h := a.Analyze(context.Background(), requestanalyzer.Input{Text: "Explain " + s}).EngineeringProfiles.List()
		if len(h) != 1 {
			t.Fatal(s, h)
		}
		if _, e := Plan(root, h[0]); e != nil {
			t.Fatal(s, e)
		}
	}
}
