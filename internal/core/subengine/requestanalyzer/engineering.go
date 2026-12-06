package requestanalyzer

import "regexp"

var dotnetMention = regexp.MustCompile(`(?i)(^|[^\pL\pN_])(?:\.net|c#)($|[^\pL\pN_])`)

// engineeringProfiles uses only explicit technology mentions in the already
// validated lexer output. These are lookup keys for the DevKit catalogue, not
// inferred installed dependencies, model context or permission to act.
type EngineeringHints [8]string

// List returns a detached, bounded list for the diagnostic snapshot.
func (h EngineeringHints) List() []string {
	var out []string
	for _, id := range h {
		if id != "" {
			out = append(out, id)
		}
	}
	return out
}

func engineeringProfiles(t []string, text string) EngineeringHints {
	var out EngineeringHints
	n := 0
	add := func(id string, match bool) {
		if match && n < len(out) {
			out[n] = id
			n++
		}
	}
	add("go-indexed", has(t, "pebble") && has(t, "roaring", "roaring64"))
	add("go-gui", has(t, "fairy") && has(t, "gui", "dsl", "go", "интерфейс"))
	add("go-gui-gio", has(t, "gio") && has(t, "gui", "go", "интерфейс"))
	add("go-gui-fyne", has(t, "fyne"))
	add("local-sql", has(t, "sqlite"))
	add("local-analytics", has(t, "duckdb"))
	add("server-sql", has(t, "postgresql", "postgres"))
	add("go-web", phrase(t, "net", "http") && has(t, "go"))
	add("python-web", has(t, "fastapi"))
	add("python-django", has(t, "django"))
	add("python-flask", has(t, "flask"))
	add("powershell", has(t, "powershell", "pwsh"))
	web := phrase(t, "asp", "net") || has(t, "aspnet")
	gui := has(t, "wpf", "winforms")
	add("dotnet-web", web)
	add("dotnet-gui", gui)
	// The lexer removes punctuation; bare "net" or "c" is not evidence.
	add("dotnet-project", !web && !gui && (has(t, "dotnet", "csharp", "csproj") || dotnetMention.MatchString(text)))
	add("rust-web", has(t, "axum"))
	add("frontend-next", phrase(t, "next", "js"))
	add("frontend-react", has(t, "react") && !phrase(t, "next", "js"))
	add("frontend-vue", has(t, "vue", "nuxt"))
	add("frontend-angular", has(t, "angular"))
	add("frontend-svelte", has(t, "svelte", "sveltekit"))
	add("frontend-astro", has(t, "astro") && has(t, "frontend", "web", "сайт", "сайта"))
	add("php-web", has(t, "php", "laravel"))
	return out
}
