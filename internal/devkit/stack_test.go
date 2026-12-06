package devkit

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func putTest(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(p, []byte(content), 0600); e != nil {
		t.Fatal(e)
	}
}
func TestStackPolicyAndPresence(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "1.0")
	if e := Activate(context.Background(), root, "go", "1.0"); e != nil {
		t.Fatal(e)
	}
	s, e := Stack(root)
	if e != nil {
		t.Fatal(e)
	}
	ids := map[string]bool{}
	paths := map[string]bool{}
	for _, p := range s.Packs {
		if ids[p.ID] || paths[strings.ToLower(p.Path)] {
			t.Fatal("duplicate", p)
		}
		ids[p.ID] = true
		paths[strings.ToLower(p.Path)] = true
		if p.ID == "go" {
			if p.Version != "1.0" || p.State != "declared_present_unverified" {
				t.Fatal(p)
			}
		} else if p.State != "not_installed" || p.Version != "" {
			t.Fatal(p)
		}
	}
	for _, p := range s.Profiles {
		for _, id := range append(p.Required, p.Optional...) {
			if !ids[id] {
				t.Fatal(p.ID, id)
			}
		}
		if _, e := Plan(root, p.ID); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := Plan(root, "unknown"); e == nil {
		t.Fatal("unknown profile")
	}
	if ids["msys2"] || ids["grunt"] || !ids["flask"] || !ids["dotnet"] || !ids["powershell"] {
		t.Fatal("excluded technology")
	}
}
func TestAnalyzeProfiles(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct{ name, marker, data, want string }{{"react", "package.json", `{"dependencies":{"react":"19","next":"16"}}`, "frontend-next"}, {"vue", "package.json", `{"devDependencies":{"vue":"3"}}`, "frontend-vue"}, {"node", "package.json", `{"dependencies":{"fastify":"5"}}`, "node-web"}, {"go", "go.mod", "module m\nrequire github.com/gin-gonic/gin v1.0.0", "go-web"}, {"python", "requirements.txt", "fastapi==1.0.0", "python-web"}, {"rust", "Cargo.toml", "[dependencies]\naxum=\"1\"", "rust-web"}, {"php", "composer.json", "{}", "php-web"}, {"static", "index.html", "<!doctype html>", "static-web"}, {"native", "CMakeLists.txt", "project(test)", "native"}} {
		t.Run(tc.name, func(t *testing.T) {
			p := t.TempDir()
			putTest(t, p, tc.marker, tc.data)
			r, e := Analyze(root, p)
			if e != nil || r.Selected != tc.want || len(r.Candidates) != 1 {
				t.Fatal(r, e)
			}
		})
	}
	p := t.TempDir()
	putTest(t, p, "package.json", `{"dependencies":{"react":"19","express":"5"}}`)
	putTest(t, p, "go.mod", "module example")
	r, e := Analyze(root, p)
	if e != nil || r.Selected != "" || len(r.Candidates) != 3 {
		t.Fatal(r, e)
	}
}
func TestAnalyzeBoundsAndNoFollow(t *testing.T) {
	root, p := t.TempDir(), t.TempDir()
	putTest(t, p, "package.json", `{"dependencies":{"react":"19"}}`)
	putTest(t, p, "package-lock.json", strings.Repeat("x", 2<<20))
	if r, e := Analyze(root, p); e != nil || r.Selected != "frontend-react" || len(r.Markers) != 2 {
		t.Fatal(r, e)
	}
	putTest(t, p, "package.json", "null")
	if _, e := Analyze(root, p); e == nil {
		t.Fatal("null manifest")
	}
	putTest(t, p, "package.json", strings.Repeat("x", (1<<20)+1))
	if _, e := Analyze(root, p); e == nil {
		t.Fatal("oversized manifest")
	}
	if _, e := Analyze(root, filepath.Dir(root)); e == nil {
		t.Fatal("ancestor accepted")
	}
	if e := os.Remove(filepath.Join(p, "package.json")); e != nil {
		t.Fatal(e)
	}
	outside := filepath.Join(t.TempDir(), "package.json")
	putTest(t, filepath.Dir(outside), "package.json", "{}")
	if e := os.Symlink(outside, filepath.Join(p, "package.json")); e == nil {
		if _, e := Analyze(root, p); e == nil {
			t.Fatal("link accepted")
		}
	}
}
func TestWebPackageAndSharedLimit(t *testing.T) {
	root, p := t.TempDir(), t.TempDir()
	putTest(t, p, "index.html", "<h1>Привет</h1>")
	putTest(t, p, "assets/Стили.css", "body{}")
	a, e := PackageWeb(context.Background(), root, p)
	if e != nil || a.Files != 2 || a.Artifact == "" || len(a.SHA256) != 64 {
		t.Fatal(a, e)
	}
	b, e := PackageWeb(context.Background(), root, p)
	if e != nil || a.SHA256 != b.SHA256 {
		t.Fatal(a, b, e)
	}
	z, e := zip.OpenReader(a.Artifact)
	if e != nil {
		t.Fatal(e)
	}
	if len(z.File) != 2 || z.File[0].Name != "assets/Стили.css" || z.File[1].Name != "index.html" {
		t.Fatal(z.File)
	}
	z.Close()
	if _, e = PackageWeb(context.Background(), root, p); e != nil {
		t.Fatal(e)
	}
	if _, e = PackageWeb(context.Background(), root, p); e == nil {
		t.Fatal("workspace limit")
	}
}
func TestWebRejectsInvalidInputs(t *testing.T) {
	for _, name := range []string{".env", "secret.exe", "node_modules/file.js", "vendor/file.js", "bad:name.js"} {
		t.Run(name, func(t *testing.T) {
			root, p := t.TempDir(), t.TempDir()
			putTest(t, p, "index.html", "ok")
			if strings.Contains(name, ":") && os.PathSeparator == '\\' {
				t.Skip("invalid Windows filename")
			}
			putTest(t, p, name, "no")
			r, e := PackageWeb(context.Background(), root, p)
			if e == nil || r.Artifact != "" {
				t.Fatal(r, e)
			}
		})
	}
	root, p := t.TempDir(), t.TempDir()
	putTest(t, p, "index.html", "ok")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r, e := PackageWeb(ctx, root, p); e == nil || r.Artifact != "" {
		t.Fatal(r, e)
	}
	f, e := os.Create(filepath.Join(p, "large.mp4"))
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(webMaxBytes + 1); e != nil {
		t.Fatal(e)
	}
	f.Close()
	if _, e := PackageWeb(context.Background(), root, p); e == nil {
		t.Fatal("oversized accepted")
	}
	os.Remove(filepath.Join(p, "large.mp4"))
	if e := os.Symlink(filepath.Join(p, "index.html"), filepath.Join(p, "link.html")); e == nil {
		if _, e := PackageWeb(context.Background(), root, p); e == nil {
			t.Fatal("link accepted")
		}
	}
}
func TestMCPProfilePermissions(t *testing.T) {
	root, p := t.TempDir(), t.TempDir()
	putTest(t, p, "index.html", "ok")
	req := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"devkit_analyze","arguments":{}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"devkit_web_package","arguments":{}}}
`
	for _, web := range []bool{false, true} {
		var out bytes.Buffer
		if e := mcp(strings.NewReader(req), &out, root, p, false, web, false); e != nil {
			t.Fatal(e)
		}
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		if len(lines) != 4 || strings.Contains(lines[1], "devkit_web_package") != web || strings.Contains(lines[1], "devkit_go_build") || !strings.Contains(lines[2], "static-web") {
			t.Fatal(out.String())
		}
		var v map[string]any
		if e := json.Unmarshal([]byte(lines[3]), &v); e != nil {
			t.Fatal(e)
		}
		if (v["result"] != nil) != web {
			t.Fatal(v)
		}
	}
}

func TestWindowsAndFlaskProfiles(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct{ name, marker, data, want string }{
		{"CSharp", "Программа.csproj", `<Project Sdk="Microsoft.NET.Sdk"><PropertyGroup><TargetFramework>net10.0</TargetFramework></PropertyGroup></Project>`, "dotnet-project"},
		{"ASP", "Web.csproj", `<Project Sdk="Microsoft.NET.Sdk.Web"/>`, "dotnet-web"},
		{"WPF", "UI.csproj", `<Project><PropertyGroup><UseWPF>true</UseWPF></PropertyGroup></Project>`, "dotnet-gui"},
		{"PS", "Tool.psm1", `throw 'must not run'`, "powershell"},
		{"Flask", "requirements.txt", "Flask==3.1.0\n", "python-flask"},
		{"NotFlask", "requirements.txt", "flask-sqlalchemy==3.0\n# flask\n", "python-project"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := t.TempDir()
			putTest(t, p, tc.marker, tc.data)
			r, e := Analyze(root, p)
			if e != nil || r.Selected != tc.want {
				t.Fatal(r, e)
			}
			if tc.want != "python-project" && len(r.Recommendations) == 0 {
				t.Fatal("missing recommendations")
			}
		})
	}
	p := t.TempDir()
	putTest(t, p, "go.mod", "module m")
	putTest(t, p, "build.ps1", "exit 99")
	r, e := Analyze(root, p)
	if e != nil || r.Selected != "go-project" {
		t.Fatal(r, e)
	}
	site := t.TempDir()
	putTest(t, site, "index.html", "<html>")
	putTest(t, site, "deploy.ps1", "exit 99")
	r, e = Analyze(root, site)
	if e != nil || r.Selected != "static-web" {
		t.Fatal(r, e)
	}
	putTest(t, p, "Bad.csproj", `<!DOCTYPE Project [<!ENTITY x SYSTEM "file:///etc/passwd">]><Project/>`)
	if _, e := Analyze(root, p); e == nil {
		t.Fatal("XML directive accepted")
	}
}
