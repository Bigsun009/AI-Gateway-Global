package devkit

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// The curated catalogue is policy, not a dependency installer. A pack that is
// present is still unqualified until an execution-specific verification runs.
type StackPack struct {
	ID           string `json:"id"`
	Path         string `json:"path"`
	Technologies string `json:"technologies"`
	State        string `json:"state"`
	Selection    string `json:"selection"`
	Version      string `json:"version,omitempty"`
}
type Profile struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Required []string `json:"required"`
	Optional []string `json:"optional,omitempty"`
}
type StackReport struct {
	Packs    []StackPack `json:"packs"`
	Profiles []Profile   `json:"profiles"`
	Policy   string      `json:"policy"`
}

// All additional packages remain absent until a sealed pack is supplied.
var packs = []struct{ id, path, tech string }{
	{"go", "SDK/Go", "Go, net/http, Go Modules, vendor, Go Test, Go Vet"},
	{"python", "SDK/Python", "CPython, pip"}, {"rust", "SDK/Rust", "rustc, Cargo, Clippy, rustfmt"},
	{"dotnet", "SDK/.NET", ".NET 10 LTS SDK, C#, Roslyn, MSBuild, NuGet, ASP.NET Core, WPF, WinForms"},
	{"powershell", "Tools/PowerShell", "PowerShell 7 LTS, controlled automation"},
	{"flask", "Libraries/Python/Flask", "Flask, Jinja, Werkzeug, Waitress (production WSGI)"},
	{"node", "SDK/Node.js", "Node.js, npm"}, {"php", "SDK/PHP", "PHP, PDO, FastCGI"}, {"mingw", "SDK/MinGW", "LLVM, Clang, LLD, MinGW-w64"},
	{"fairy", "Libraries/Go/Fairy", "Fairy"}, {"gio", "Libraries/Go/Gio", "Gio"}, {"fyne", "Libraries/Go/Fyne", "Fyne"},
	{"go-web", "Libraries/Go/Web", "Compatibility detection only; approved P03 starts with net/http and html/template"},
	{"python-web", "Libraries/Python/Web", "FastAPI, Pydantic, Uvicorn, HTTPX"},
	{"rust-web", "Libraries/Rust/Web", "Compatibility detection only; Rust Web framework not in P03 target"},
	{"typescript", "Tools/TypeScript", "TypeScript compiler"},
	{"htmx", "Libraries/JavaScript/HTMX", "HTMX"},
	{"tailwind", "Libraries/JavaScript/Tailwind", "Tailwind CSS"},
	{"next", "Libraries/JavaScript/Next", "Next.js (SSR / full-stack React when required)"},
	{"django", "Libraries/Python/Django", "Django (admin, ORM, existing projects)"},
	{"pgvector", "Databases/Extensions/pgvector", "pgvector for PostgreSQL (ABI-specific)"},
	{"yjs", "Libraries/JavaScript/Yjs", "Yjs (collaborative editing)"},
	{"zstd", "Libraries/Compression/Zstd", "Zstandard (when measured)"},

	{"frontend", "Libraries/JavaScript/Frontend", "Compatibility detection only; Vite and Zod not in P03 target"},
	{"react", "Libraries/JavaScript/React", "React; existing Next.js projects remain compatible"}, {"vue", "Libraries/JavaScript/Vue", "Vue.js, Pinia, Nuxt"},
	{"angular", "Libraries/JavaScript/Angular", "Angular"}, {"svelte", "Libraries/JavaScript/Svelte", "Svelte, SvelteKit"}, {"astro", "Libraries/JavaScript/Astro", "Astro"},
	{"node-web", "Libraries/JavaScript/Server", "Fastify, Drizzle; existing Express/NestJS projects remain compatible"}, {"php-web", "Libraries/PHP/Web", "Laravel"},
	{"python-gui", "Libraries/Python/GUI", "PySide6"}, {"rust-gui", "Libraries/Rust/GUI", "egui; existing Slint projects remain compatible"},
	{"api", "Libraries/API", "OpenAPI, GraphQL, gRPC, Protocol Buffers, WebSocket, SSE, HTTP/2, HTTP/3, QUIC, OAuth 2.0, OpenID Connect, JWT, TLS"},
	{"wasm", "Tools/WebAssembly", "WebAssembly, wasm-bindgen"}, {"git", "Tools/Git", "Git"}, {"cmake", "Tools/CMake", "CMake"}, {"ninja", "Tools/Ninja", "Ninja"}, {"graphviz", "Tools/Graphviz", "Graphviz"}, {"pnpm", "Tools/pnpm", "pnpm"}, {"uv", "Tools/uv", "uv"}, {"composer", "Tools/Composer", "Composer"},
	{"caddy", "Servers/Caddy", "Caddy"}, {"sqlite", "Databases/SQLite", "SQLite, FTS5, R*Tree, JSON"}, {"postgresql", "Databases/PostgreSQL", "PostgreSQL"}, {"mysql", "Databases/MySQL", "MySQL"}, {"duckdb", "Databases/DuckDB", "DuckDB"}, {"pebble", "Libraries/Go/Pebble", "Pebble"}, {"roaring", "Libraries/Go/Roaring", "Roaring64 bitmaps"}, {"mongodb", "Databases/MongoDB", "MongoDB"}, {"valkey", "Databases/Valkey", "Valkey / Redis protocol"},
	{"playwright", "Testing/Playwright", "Playwright, Chromium; other engines only for cross-browser qualification"}, {"web-quality", "Testing/Web", "Vitest, ESLint, Prettier, Lighthouse, axe-core"}, {"python-quality", "Testing/Python", "pytest, Ruff"}, {"php-quality", "Testing/PHP", "PHPUnit"},
}
var profiles = []Profile{
	{"static-web", "Статический сайт", nil, []string{"playwright", "caddy"}},
	{"frontend-react", "React", []string{"node", "typescript", "frontend", "react"}, []string{"tailwind", "playwright", "web-quality"}},
	{"frontend-vue", "Vue", []string{"node", "vue"}, []string{"playwright", "web-quality"}},
	{"frontend-angular", "Angular", []string{"node", "angular"}, []string{"playwright", "web-quality"}},
	{"frontend-svelte", "Svelte", []string{"node", "svelte"}, []string{"playwright", "web-quality"}},
	{"frontend-astro", "Astro", []string{"node", "astro"}, []string{"playwright", "web-quality"}},
	{"node-web", "Node.js / Web", []string{"node", "node-web"}, []string{"postgresql", "sqlite", "web-quality"}},
	{"node-project", "Node.js", []string{"node"}, []string{"typescript", "pnpm", "web-quality"}},
	{"go-project", "Go", []string{"go"}, []string{"git", "mingw"}},
	{"go-web", "Go / Web (net/http)", []string{"go"}, []string{"htmx", "sqlite", "postgresql", "caddy"}},
	{"go-gui", "Go / Desktop (Fairy + DSL)", []string{"go", "fairy"}, nil},
	{"go-gui-gio", "Go / Desktop (Gio)", []string{"go", "gio"}, nil},
	{"go-gui-fyne", "Go / Desktop (existing Fyne)", []string{"go", "fyne"}, nil},
	{"go-indexed", "Go / Indexed storage (Pebble + Roaring64)", []string{"go", "pebble", "roaring"}, nil},
	{"local-sql", "Локальная транзакционная БД", []string{"sqlite"}, nil},
	{"local-analytics", "Локальная SQL-аналитика", []string{"duckdb"}, nil},
	{"server-sql", "Серверная SQL БД", []string{"postgresql"}, nil},
	{"frontend-next", "Next.js (SSR)", []string{"node", "typescript", "react", "next"}, []string{"playwright", "web-quality"}},
	{"dotnet-project", "C# / .NET", []string{"dotnet"}, []string{"git"}},
	{"dotnet-web", "C# / ASP.NET Core", []string{"dotnet"}, []string{"sqlite", "postgresql", "caddy"}},
	{"dotnet-gui", "C# / Windows Desktop (WPF / WinForms)", []string{"dotnet"}, nil},
	{"powershell", "PowerShell / Автоматизация", []string{"powershell"}, nil},
	{"python-flask", "Python / Flask (WSGI)", []string{"python", "flask"}, []string{"sqlite", "postgresql", "python-quality"}},
	{"python-django", "Python / Django", []string{"python", "django"}, []string{"sqlite", "postgresql", "python-quality"}},
	{"python-project", "Python", []string{"python"}, []string{"uv", "python-quality"}},
	{"python-web", "Python / Web", []string{"python", "python-web"}, []string{"postgresql", "sqlite", "python-quality"}},
	{"python-gui", "Python / Desktop", []string{"python", "python-gui"}, []string{"python-quality"}},
	{"rust-project", "Rust", []string{"rust"}, []string{"mingw", "git"}},
	{"rust-web", "Rust / Web", []string{"rust", "rust-web"}, []string{"postgresql", "sqlite", "api"}},
	{"rust-gui", "Rust / Desktop", []string{"rust", "rust-gui"}, []string{"mingw"}},
	{"php-web", "PHP / Web", []string{"php"}, []string{"composer", "php-web", "mysql", "caddy", "php-quality"}},
	{"native", "Нативная сборка", []string{"mingw"}, []string{"cmake", "ninja"}},
	{"wasm", "WebAssembly", []string{"rust", "wasm"}, []string{"node"}},
}

func selection(id string) string {
	switch id {
	case "fyne", "vue", "angular", "svelte", "astro", "mongodb", "valkey", "frontend", "rust-web", "go-web", "next", "tailwind", "django", "pgvector", "yjs", "node-web", "php-web", "python-gui", "wasm", "api", "pnpm", "uv", "composer", "caddy", "web-quality", "php-quality":
		return "compatibility"
	case "go", "fairy":
		return "default"
	default:
		return "conditional"
	}
}

func stackLocations() map[string][]string {
	m := make(map[string][]string, len(packs))
	for _, p := range packs {
		m[p.id] = strings.Split(p.path, "/")
	}
	return m
}
func Stack(root string) (StackReport, error) {
	inv, e := Inventory(root)
	if e != nil {
		return StackReport{}, e
	}
	present := map[string]Component{}
	for _, c := range inv.Components {
		present[c.ID] = c
	}
	r := StackReport{Policy: "Legacy discovery catalogue: default = Go-first; conditional = explicit need; compatibility = not a P03 recommendation. Use stack_registry / stack_profile for approved P03 combinations.", Packs: make([]StackPack, 0, len(packs)), Profiles: make([]Profile, 0, len(profiles))}
	for _, p := range packs {
		x := StackPack{ID: p.id, Path: p.path, Technologies: p.tech, State: "not_installed", Selection: selection(p.id)}
		if c, ok := present[p.id]; ok {
			x.State = c.State
			x.Version = c.Version
		}
		r.Packs = append(r.Packs, x)
	}
	for _, p := range profiles {
		r.Profiles = append(r.Profiles, Profile{p.ID, p.Title, append([]string{}, p.Required...), append([]string(nil), p.Optional...)})
	}
	return r, nil
}

type ProjectReport struct {
	Markers         []string    `json:"markers"`
	Candidates      []string    `json:"candidate_profiles"`
	Selected        string      `json:"selected_profile,omitempty"`
	Required        []StackPack `json:"required_packs"`
	Optional        []StackPack `json:"optional_packs"`
	Notes           []string    `json:"notes"`
	Recommendations []Advice    `json:"recommendations,omitempty"`
}

func Plan(root, id string) (ProjectReport, error) {
	r := ProjectReport{Markers: []string{}, Candidates: []string{id}, Selected: id, Required: []StackPack{}, Optional: []StackPack{}, Notes: []string{"Pack presence is not dependency closure, ABI compatibility, or runtime qualification. Legacy detection profile does not authorize stack changes; consult approved P03 registry."}}
	s, e := Stack(root)
	if e != nil {
		return r, e
	}
	m := map[string]StackPack{}
	for _, p := range s.Packs {
		m[p.ID] = p
	}
	for _, p := range s.Profiles {
		if p.ID == id {
			for _, v := range p.Required {
				r.Required = append(r.Required, m[v])
			}
			for _, v := range p.Optional {
				r.Optional = append(r.Optional, m[v])
			}
			r.Recommendations, e = Recommendations(root, []string{id})
			if e != nil {
				r.Notes = append(r.Notes, "Recommendations unavailable: "+e.Error())
				r.Recommendations = nil
			}
			return r, nil
		}
	}
	return r, fmt.Errorf("unknown profile %q", id)
}

// Read only fixed, bounded root manifests. No scripts, package installation,
// recursive project scan, or automatic technology migration.
func manifestBytes(r *os.Root, name string, content bool) ([]byte, bool, error) {
	s, e := r.Lstat(name)
	if os.IsNotExist(e) {
		return nil, false, nil
	}
	if e != nil {
		return nil, false, e
	}
	if !s.Mode().IsRegular() || (content && s.Size() > 1<<20) {
		return nil, false, fmt.Errorf("invalid or oversized project marker %s", name)
	}
	if !content {
		return nil, true, nil
	}
	f, e := r.Open(name)
	if e != nil {
		return nil, false, e
	}
	defer f.Close()
	now, e := f.Stat()
	if e != nil {
		return nil, false, e
	}
	if !now.Mode().IsRegular() || !os.SameFile(s, now) {
		return nil, false, fmt.Errorf("changed project marker %s", name)
	}
	b, e := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if len(b) > 1<<20 {
		return nil, false, fmt.Errorf("oversized project marker %s", name)
	}
	return b, true, e
}
func Analyze(root, project string) (ProjectReport, error) {
	r := ProjectReport{Markers: []string{}, Candidates: []string{}, Required: []StackPack{}, Optional: []StackPack{}, Notes: []string{"Bounded root markers only; no dependencies resolved or code executed. Existing stack is not replaced."}}
	p, e := ProjectDirectory(root, project)
	if e != nil {
		return r, e
	}
	fs, e := os.OpenRoot(p)
	if e != nil {
		return r, e
	}
	defer fs.Close()
	ms := map[string][]byte{}
	for _, n := range []string{"go.mod", "go.sum", "Cargo.toml", "Cargo.lock", "pyproject.toml", "requirements.txt", "uv.lock", "package.json", "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "composer.json", "composer.lock", "index.html", "index.php", "CMakeLists.txt", "tsconfig.json"} {
		content := n == "go.mod" || n == "Cargo.toml" || n == "pyproject.toml" || n == "requirements.txt" || n == "package.json"
		b, ok, e := manifestBytes(fs, n, content)
		if e != nil {
			return r, e
		}
		if ok {
			ms[n] = b
			r.Markers = append(r.Markers, n)
		}
	}
	has := func(n string) bool { _, ok := ms[n]; return ok }
	candidates := map[string]bool{}
	add := func(id string) { candidates[id] = true }
	if has("go.mod") {
		v := string(ms["go.mod"])
		// Preserve coexisting capabilities (GUI and indexed storage may be in the same project).
		before := len(candidates)
		for _, x := range []struct{ id, marker string }{
			{"go-gui-gio", "gioui.org"},
			{"go-gui", "github.com/myparsleycat/fairy"},
			{"go-gui-fyne", "fyne.io/fyne"},
			{"go-web", "github.com/gin-gonic/gin"},
			{"go-web", "github.com/gofiber/fiber"},
			{"go-web", "github.com/a-h/templ"},
		} {
			if strings.Contains(v, x.marker) {
				add(x.id)
			}
		}
		if strings.Contains(v, "github.com/cockroachdb/pebble") && strings.Contains(v, "github.com/RoaringBitmap/roaring") {
			add("go-indexed")
		}
		if len(candidates) == before {
			add("go-project")
		}
	}
	if has("Cargo.toml") {
		v := strings.ToLower(string(ms["Cargo.toml"]))
		switch {
		case strings.Contains(v, "axum"):
			add("rust-web")
		case strings.Contains(v, "egui"), strings.Contains(v, "slint"):
			add("rust-gui")
		default:
			add("rust-project")
		}
	}
	if has("pyproject.toml") || has("requirements.txt") {
		v := strings.ToLower(string(ms["pyproject.toml"]) + "\n" + string(ms["requirements.txt"]))
		before := len(candidates)
		for _, x := range []struct{ id, pkg string }{{"python-django", "django"}, {"python-web", "fastapi"}, {"python-flask", "flask"}, {"python-gui", "pyside6"}} {
			if pythonPackageMention(v, x.pkg) {
				add(x.id)
			}
		}
		if len(candidates) == before {
			add("python-project")
		}
	}
	if has("tsconfig.json") && !has("package.json") {
		add("node-project")
	}
	if has("package.json") {
		var j struct {
			Dependencies         map[string]string `json:"dependencies"`
			DevDependencies      map[string]string `json:"devDependencies"`
			OptionalDependencies map[string]string `json:"optionalDependencies"`
		}
		if e := json.Unmarshal(ms["package.json"], &j); e != nil || len(strings.TrimSpace(string(ms["package.json"]))) == 0 || strings.TrimSpace(string(ms["package.json"]))[0] != '{' {
			return r, fmt.Errorf("invalid package.json")
		}
		deps := map[string]bool{}
		for _, m := range []map[string]string{j.Dependencies, j.DevDependencies, j.OptionalDependencies} {
			for k := range m {
				deps[k] = true
			}
		}
		if len(deps) > 4096 {
			return r, fmt.Errorf("too many declared dependencies")
		}
		found := false
		if deps["next"] {
			add("frontend-next")
			found = true
		}
		for _, v := range []struct {
			id    string
			names []string
		}{{"frontend-react", []string{"react"}}, {"frontend-vue", []string{"vue", "nuxt"}}, {"frontend-angular", []string{"@angular/core"}}, {"frontend-svelte", []string{"svelte", "@sveltejs/kit"}}, {"frontend-astro", []string{"astro"}}, {"node-web", []string{"express", "fastify", "@nestjs/core"}}} {
			if v.id == "frontend-react" && deps["next"] {
				continue
			}
			for _, n := range v.names {
				if deps[n] {
					add(v.id)
					found = true
					break
				}
			}
		}
		if !found {
			add("node-project")
		}
		if !has("package-lock.json") && !has("pnpm-lock.yaml") && !has("yarn.lock") {
			r.Notes = append(r.Notes, "JavaScript lockfile not found; offline reproducibility not established.")
		}
	}
	if has("composer.json") || has("index.php") {
		add("php-web")
	}
	if has("CMakeLists.txt") {
		add("native")
	}
	if e := detectWindowsProfiles(fs, &r, candidates); e != nil {
		return r, e
	}
	if len(candidates) == 0 && has("index.html") {
		add("static-web")
	}
	for id := range candidates {
		r.Candidates = append(r.Candidates, id)
	}
	sort.Strings(r.Candidates)
	if len(r.Candidates) == 1 {
		q, e := Plan(root, r.Candidates[0])
		if e != nil {
			return r, e
		}
		r.Selected = q.Selected
		r.Required = q.Required
		r.Optional = q.Optional
		r.Notes = append(r.Notes, q.Notes...)
		r.Recommendations = q.Recommendations
	} else if len(r.Candidates) > 1 {
		r.Notes = append(r.Notes, "Multiple profiles detected; select explicitly rather than replacing the stack.")
	} else {
		r.Notes = append(r.Notes, "No supported root markers; select a profile explicitly.")
	}
	if len(r.Candidates) != 1 {
		r.Recommendations, e = Recommendations(root, r.Candidates)
		if e != nil {
			r.Notes = append(r.Notes, "Recommendations unavailable: "+e.Error())
			r.Recommendations = nil
		}
	}
	return r, nil
}

func ProjectDirectory(root, path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("absolute project directory required")
	}
	p, e := filepath.EvalSymlinks(filepath.Clean(path))
	if e != nil {
		return "", e
	}
	r, e := filepath.EvalSymlinks(root)
	if e != nil {
		return "", e
	}
	inside := func(a, b string) bool {
		rel, e := filepath.Rel(a, b)
		return e == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	if inside(r, p) || inside(p, r) {
		return "", fmt.Errorf("project and DevKit directories must not overlap")
	}
	if e = dir(p); e != nil {
		return "", e
	}
	return p, nil
}
