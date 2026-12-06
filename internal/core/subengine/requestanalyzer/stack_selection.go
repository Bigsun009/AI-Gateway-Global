package requestanalyzer

import (
	"context"
	"strings"
)

// StackChoice is a bounded, canonical interpretation of a user preference.
// It is not a permission, installation decision, or persistent project setting.
type StackChoice struct {
	Role      string `json:"role"`
	Component string `json:"component"`
	Replaces  string `json:"replaces,omitempty"`
}

type StackSelection struct {
	Choices   [6]StackChoice
	Desktop   bool
	Web       bool
	Ambiguous bool
}

func (s StackSelection) List() []StackChoice {
	var out []StackChoice
	for _, c := range s.Choices {
		if c.Component != "" {
			out = append(out, c)
		}
	}
	return out
}

type stackTerm struct {
	role, id string
	names    []string
}

var stackTerms = []stackTerm{
	{"language", "go", []string{"go", "golang"}}, {"language", "rust", []string{"rust"}}, {"language", "python", []string{"python", "cpython"}}, {"language", "dotnet", []string{"c", "c sharp", "csharp", "dotnet", "net"}}, {"language", "php", []string{"php"}},
	{"gui", "fairy", []string{"fairy"}}, {"gui", "gio", []string{"gio", "gio ui"}}, {"gui", "rust-egui", []string{"egui", "eframe"}}, {"gui", "dotnet", []string{"wpf", "winforms"}},
	{"storage", "sqlite", []string{"sqlite", "sqlite3"}}, {"storage", "go-pebble", []string{"pebble"}}, {"storage", "go-bbolt", []string{"bbolt"}}, {"storage", "rust-redb", []string{"redb"}}, {"storage", "postgresql", []string{"postgresql", "postgres"}}, {"storage", "mysql", []string{"mysql"}}, {"storage", "duckdb", []string{"duckdb"}},
	{"web", "htmx", []string{"htmx"}}, {"web", "react", []string{"react"}}, {"web", "flask", []string{"flask"}}, {"web", "python-web", []string{"fastapi"}},
	{"compute", "rust", []string{"rust"}}, {"compute", "go", []string{"go", "golang"}}, {"compute", "mingw", []string{"c++", "cpp", "c plus plus"}}, {"compute", "python", []string{"python"}},
}

func stackTermFor(words []string, role string) (stackTerm, bool) {
	text := strings.Join(words, " ")
	for _, s := range stackTerms {
		if role != "" && role != s.role {
			continue
		}
		// Bare 'c' is not reliably C#: lexical punctuation was discarded.
		if text == "c" || text == "net" {
			continue
		}
		for _, name := range s.names {
			if text == name {
				return s, true
			}
		}
	}
	return stackTerm{}, false
}
func trimPrefix(t []string, p ...string) ([]string, bool) {
	if len(t) < len(p) {
		return t, false
	}
	for i, w := range p {
		if t[i] != w {
			return t, false
		}
	}
	return t[len(p):], true
}

// ParseStackSelection deliberately recognizes a small grammar. It never echoes
// user text, infers a global policy, or turns a technology mention into a command.
// The unmodified original message still reaches the agent. Unrecognized or
// conflicting explicit selections are marked for clarification rather than guessed.
func (Analyzer) ParseStackSelection(ctx context.Context, text string) (out StackSelection) {
	t, why := tokens(ctx, text)
	if why != Unclassified || len(t) == 0 || strings.ContainsAny(text, "?\x00") {
		return
	}
	if has(t, "не", "нельзя", "запрещено", "not", "never", "no", "без", "without", "если", "if", "unless", "когда", "when", "раньше", "ранее", "previously", "вчера") {
		return
	}
	// Do not infer choices from consultations or historical descriptions.
	if has(t, "объясни", "расскажи", "сравни", "explain", "compare", "describe", "можно", "можешь", "could", "would", "should", "как", "how") {
		return
	}
	normalized := strings.NewReplacer("C#", "csharp", "c#", "csharp", ".NET", "dotnet", ".net", "dotnet", "C++", "cpp", "c++", "cpp").Replace(text)
	clauses := strings.FieldsFunc(normalized, func(r rune) bool { return r == ',' || r == ';' || r == '\n' })
	if len(clauses) > 32 {
		return StackSelection{Ambiguous: true}
	}
	active := false
	conflict := map[string]bool{}
	add := func(term stackTerm, previous string) {
		if conflict[term.role] {
			return
		}
		for i, c := range out.Choices {
			if c.Role == term.role {
				if c.Component == term.id {
					if previous != "" {
						out.Choices[i].Replaces = previous
					}
					return
				}
				if previous == c.Component {
					out.Choices[i] = StackChoice{term.role, term.id, previous}
					return
				}
				out.Choices[i] = StackChoice{}
				conflict[term.role] = true
				out.Ambiguous = true
				return
			}
		}
		for i, c := range out.Choices {
			if c.Component == "" {
				out.Choices[i] = StackChoice{term.role, term.id, previous}
				return
			}
		}
		out.Ambiguous = true
	}
	for _, clause := range clauses {
		if ctx.Err() != nil {
			return StackSelection{}
		}
		w, reason := tokens(ctx, clause)
		if reason != Unclassified || len(w) == 0 {
			continue
		}
		for _, p := range [][]string{{"а"}, {"and"}, {"пожалуйста"}, {"теперь"}, {"в", "этом", "проекте"}, {"для", "этой", "задачи"}, {"please"}, {"now"}, {"for", "this", "project"}} {
			if rest, ok := trimPrefix(w, p...); ok {
				w = rest
			}
		}
		if len(w) == 0 {
			continue
		}
		role := ""
		recognized := false
		for _, p := range []struct {
			role   string
			prefix []string
		}{
			{"language", []string{"основной", "код", "на"}}, {"language", []string{"ядро", "на"}}, {"language", []string{"core", "in"}}, {"language", []string{"main", "code", "in"}},
			{"gui", []string{"gui", "на"}}, {"gui", []string{"gui", "написать", "на"}}, {"gui", []string{"интерфейс", "на"}}, {"gui", []string{"gui", "with"}}, {"gui", []string{"gui"}},
			{"compute", []string{"вычисления", "на"}}, {"compute", []string{"вычислители", "на"}}, {"compute", []string{"compute", "in"}},
			{"storage", []string{"хранилище", "на"}}, {"storage", []string{"бд", "на"}}, {"storage", []string{"storage", "with"}},
			{"web", []string{"frontend", "на"}}, {"web", []string{"frontend", "with"}},
		} {
			if rest, ok := trimPrefix(w, p.prefix...); ok {
				role = p.role
				w = rest
				recognized = true
				break
			}
		}
		if !recognized && has(w[:1], "используй", "примени", "выбери", "use", "prefer") {
			w = w[1:]
			recognized = true
		}
		if !recognized && has(w[:1], "напиши", "разработай", "создай", "write", "develop", "create", "implement") {
			active = true
			out.Desktop = out.Desktop || (has(w, "windows", "desktop", "gui", "интерфейс", "настольное", "настольную") && !has(w, "cli", "консольную", "консольный", "консольное", "console"))
			out.Web = out.Web || has(w, "web", "веб", "сайт", "сайта", "frontend")
			// Only a terminal 'на/in <known technology>' is a selection.
			for i := len(w) - 2; i >= 1; i-- {
				if has(w[i:i+1], "на", "in") {
					tail := w[i+1:]
					if term, ok := stackTermFor(tail, "language"); ok {
						add(term, "")
					} else if !(len(tail) == 1 && has(tail, "windows", "linux", "macos")) {
						out.Ambiguous = true
					}
					break
				}
			}
			continue
		}
		if !recognized {
			if !active {
				return StackSelection{}
			}
			continue
		}
		active = true
		if len(w) == 0 {
			out.Ambiguous = true
			continue
		}
		previous := ""
		split := -1
		for i, s := range w {
			if s == "вместо" || s == "instead" {
				split = i
				break
			}
		}
		if split >= 0 {
			rhs := w[split+1:]
			if len(rhs) > 0 && rhs[0] == "of" {
				rhs = rhs[1:]
			}
			term, ok := stackTermFor(w[:split], role)
			if !ok {
				out.Ambiguous = true
				continue
			}
			old, ok := stackTermFor(rhs, term.role)
			if !ok || old.id == term.id {
				out.Ambiguous = true
				continue
			}
			previous = old.id
			w = w[:split]
		}
		term, ok := stackTermFor(w, role)
		if !ok {
			out.Ambiguous = true
			continue
		}
		add(term, previous)
	}
	if !active || ctx.Err() != nil {
		return StackSelection{}
	}
	return out
}
