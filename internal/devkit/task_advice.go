package devkit

import (
	"context"
	"fmt"
)

// TaskPreference is mapped by Core from bounded HRA evidence, not from remote
// tool arguments. A selected profile is still advice, never an SDK command.
type TaskPreference struct {
	Role      string `json:"role"`
	Component string `json:"component"`
	Replaces  string `json:"replaces,omitempty"`
}
type TaskAdviceInput struct {
	Choices                 []TaskPreference
	MentionProfiles         []string
	Desktop, Web, Ambiguous bool
}
type TaskStackAdvice struct {
	Schema            int                      `json:"schema"`
	Scope             string                   `json:"scope"`
	State             string                   `json:"state"`
	Revision          string                   `json:"revision"`
	InventoryState    string                   `json:"inventory_state"`
	Policy            string                   `json:"policy"`
	Choices           []TaskPreference         `json:"user_choices"`
	MentionedProfiles []string                 `json:"mentioned_profile_candidates,omitempty"`
	Profiles          []TargetProfile          `json:"recommended_profiles"`
	Components        []RegistryComponentState `json:"components"`
	Notes             []string                 `json:"notes"`
}

const TaskAdvicePolicy = "Явные указания пользователя имеют приоритет над рекомендациями. Сохранить утверждённые решения и существующий стек; при конфликте согласовать изменение архитектуры. Профили можно комбинировать и менять по компонентам. Required внутри профиля — минимальный состав именно этого варианта, а не обязательное требование задачи. Не скачивать, не активировать и не расширять права автоматически."

// ComposeTaskAdvice works on the trusted catalogue and detached availability
// snapshot. It does not parse user text, inspect project contents or change state.
func ComposeTaskAdvice(r RegistryReport, in TaskAdviceInput) TaskStackAdvice {
	out := TaskStackAdvice{Schema: 1, Scope: "task", State: "advisory", Revision: r.Revision, InventoryState: r.InventoryState, Policy: TaskAdvicePolicy, Choices: []TaskPreference{}, Profiles: []TargetProfile{}, Components: []RegistryComponentState{}, Notes: []string{"Существующий стек проекта здесь не исследован; рекомендации не являются миграцией или итоговым планом."}}
	known := map[string]RegistryComponentState{}
	for _, c := range r.Components {
		known[c.ID] = c
	}
	roles := map[string]string{}
	replaced := map[string]bool{}
	used := map[string]bool{}
	for _, c := range in.Choices {
		if len(out.Choices) >= 6 {
			in.Ambiguous = true
			break
		}
		if _, ok := known[c.Component]; !ok {
			in.Ambiguous = true
			continue
		}
		switch c.Role {
		case "language", "gui", "storage", "compute", "web":
		default:
			in.Ambiguous = true
			continue
		}
		if old, ok := roles[c.Role]; ok {
			if old != c.Component {
				in.Ambiguous = true
			}
			continue
		}
		if c.Replaces != "" {
			if _, ok := known[c.Replaces]; !ok {
				in.Ambiguous = true
				continue
			}
			replaced[c.Replaces] = true
		}
		roles[c.Role] = c.Component
		out.Choices = append(out.Choices, c)
		used[c.Component] = true
	}
	ids := map[string]bool{}
	add := func(id string) {
		if id != "" {
			ids[id] = true
		}
	}
	lang, gui, storage, web, compute := roles["language"], roles["gui"], roles["storage"], roles["web"], roles["compute"]
	if in.Ambiguous {
		out.State = "clarification_needed"
		out.Notes = append(out.Notes, "Часть указаний не распознана однозначно. Не подбирать замену автоматически; учитывать исходное сообщение пользователя.")
	} else {
		// Only default to Go for a clearly desktop-oriented new task, never for a
		// bare continuation or a standalone GUI/storage replacement.
		if lang == "" && gui == "" && in.Desktop && !in.Web {
			add("go-desktop")
		}
		if lang == "" && gui == "" && in.Web && !in.Desktop && web == "" {
			add("go-web")
		}
		switch lang {
		case "go":
			if gui == "" && in.Desktop && !in.Web {
				add("go-desktop")
			} else if gui == "" && in.Web && !in.Desktop {
				add("go-web")
			} else if gui != "fairy" && gui != "gio" {
				add("go-cli")
			}
		case "rust":
			if gui == "" && in.Desktop {
				add("rust-desktop")
			} else if gui != "rust-egui" {
				add("rust-native")
			}
		case "python":
			if in.Web && web == "" {
				add("python-web")
			} else if web == "" {
				add("python-data")
			}
		case "dotnet":
			if gui == "" && in.Desktop {
				add("dotnet-desktop")
			}
		case "php":
			add("php-hosting")
		}
		switch gui {
		case "fairy":
			add("go-desktop")
		case "gio":
			add("go-graphics")
		case "rust-egui":
			add("rust-desktop")
		case "dotnet":
			add("dotnet-desktop")
		}
		switch storage {
		case "sqlite":
			if lang == "go" {
				add("go-sql")
			} else if lang == "rust" {
				add("rust-sql")
			} else {
				out.Notes = append(out.Notes, "Драйвер SQLite зависит от языка проекта; не выбран автоматически.")
			}
		case "go-pebble":
			add("go-indexed")
		case "go-bbolt":
			add("go-kv")
		case "rust-redb":
			add("rust-kv")
		case "postgresql":
			if lang == "go" {
				add("server-postgres")
			}
		case "mysql":
			if lang == "go" {
				used["go-mysql"] = true
			}
		case "duckdb":
			add("analytics")
		}
		switch web {
		case "react":
			add("react-ui")
		case "htmx":
			add("static-web")
		case "flask":
			add("python-web")
		case "python-web":
			add("python-api")
		}
		switch compute {
		case "rust":
			if lang != "rust" {
				add("rust-native")
			}
		case "mingw":
			add("native-cpp")
		case "python":
			if lang != "python" {
				add("python-data")
			}
		case "go":
			if lang != "go" {
				add("go-cli")
			}
		}
		if lang != "" && ((gui == "fairy" || gui == "gio") && lang != "go" || gui == "rust-egui" && lang != "rust" || gui == "dotnet" && lang != "dotnet" || compute != "" && compute != lang) {
			out.Notes = append(out.Notes, "Гибридный стек: язык ядра сохраняется, границу и способ взаимодействия исполнителей/GUI нужно согласовать и проверить.")
		}
		// Do not reintroduce a replaced component as a default or optional
		// suggestion. Preserve separate explicitly selected roles.
		excluded := func(k string) bool { return incompatibleChoice(k, roles, replaced, used) }
		compatible := map[string]bool{}
		for _, p := range r.Profiles {
			ok := true
			for _, k := range p.Required {
				if excluded(k) {
					ok = false
					break
				}
			}
			compatible[p.ID] = ok
		}
		for _, p := range r.Profiles {
			if !ids[p.ID] {
				continue
			}
			if !compatible[p.ID] {
				continue
			}
			// Make detached filtered copies; the registry itself remains intact.
			optional := []string{}
			for _, k := range p.Optional {
				if !excluded(k) {
					optional = append(optional, k)
				}
			}
			p.Optional = optional
			alternatives := []string{}
			for _, id := range p.Alternatives {
				if compatible[id] {
					alternatives = append(alternatives, id)
				}
			}
			p.Alternatives = alternatives
			p.Required = append([]string(nil), p.Required...)
			out.Profiles = append(out.Profiles, p)
			for _, k := range p.Required {
				used[k] = true
			}
		}
	}
	// Existing HRA technology mentions are only lookup candidates, never
	// choices or a reason to migrate. Map legacy IDs to trusted catalogue IDs.
	if !in.Ambiguous {
		mapping := map[string]string{"go-indexed": "go-indexed", "go-gui": "go-desktop", "go-gui-gio": "go-graphics", "go-web": "go-web", "local-analytics": "analytics", "server-sql": "server-postgres", "python-web": "python-api", "python-flask": "python-web", "powershell": "windows-automation", "dotnet-gui": "dotnet-desktop", "frontend-react": "react-ui", "php-web": "php-hosting"}
		seen := map[string]bool{}
		for _, hint := range in.MentionProfiles {
			id := mapping[hint]
			if id == "" || seen[id] || len(out.MentionedProfiles) >= 8 {
				continue
			}
			for _, p := range r.Profiles {
				if p.ID != id {
					continue
				}
				ok := true
				for _, k := range p.Required {
					if incompatibleChoice(k, roles, replaced, used) {
						ok = false
						break
					}
				}
				if ok {
					seen[id] = true
					out.MentionedProfiles = append(out.MentionedProfiles, id)
				}
			}
		}
	}
	for _, c := range r.Components {
		if used[c.ID] {
			out.Components = append(out.Components, c)
		}
	}
	if len(out.Choices) == 0 && len(out.Profiles) == 0 && len(out.MentionedProfiles) == 0 && !in.Ambiguous {
		out.State = "no_task_selection"
	}
	return out
}

func QueryTaskAdvice(ctx context.Context, in TaskAdviceInput) (TaskStackAdvice, error) {
	r, e := QueryRegistryReport(ctx)
	if e != nil {
		return TaskStackAdvice{}, e
	}
	return ComposeTaskAdvice(r, in), nil
}

type ContextualProfileReport struct {
	RegistryProfileReport
	TaskContext      TaskStackAdvice `json:"task_context"`
	ProfileConflicts []string        `json:"profile_conflicts,omitempty"`
}

func QueryContextualProfile(ctx context.Context, id string, in TaskAdviceInput) (ContextualProfileReport, error) {
	// Reject unknown IDs before launching the inventory sidecar.
	found := false
	for _, p := range RegistryProfileIDs() {
		if p == id {
			found = true
			break
		}
	}
	if !found {
		return ContextualProfileReport{}, fmt.Errorf("unknown registry profile")
	}
	r, e := QueryRegistryReport(ctx)
	if e != nil {
		return ContextualProfileReport{}, e
	}
	p, e := SelectRegistryProfile(r, id)
	if e != nil {
		return ContextualProfileReport{}, e
	}
	advice := ComposeTaskAdvice(r, in)
	out := ContextualProfileReport{RegistryProfileReport: p, TaskContext: advice}
	roles := map[string]string{}
	replaced := map[string]bool{}
	used := map[string]bool{}
	for _, c := range advice.Choices {
		roles[c.Role] = c.Component
		used[c.Component] = true
		if c.Replaces != "" {
			replaced[c.Replaces] = true
		}
	}
	for _, k := range append(append([]string(nil), p.Profile.Required...), p.Profile.Optional...) {
		if incompatibleChoice(k, roles, replaced, used) {
			out.ProfileConflicts = append(out.ProfileConflicts, k)
		}
	}
	return out, nil
}

// GUI and primary storage choices supersede suggestions in the same role.
// This is an advisory exclusion, not a ban on additional components.
func incompatibleChoice(id string, roles map[string]string, replaced, explicit map[string]bool) bool {
	if explicit[id] {
		return false
	}
	if replaced[id] {
		return true
	}
	gui := roles["gui"]
	if gui != "" && (id == "fairy" || id == "gio" || id == "rust-egui") && id != gui {
		return true
	}
	family := func(s string) string {
		switch s {
		case "sqlite", "go-sqlite", "go-sqlite-libc", "go-sqlite-mathutil", "go-sqlite-memory", "rust-rusqlite", "rust-libsqlite":
			return "sqlite"
		case "postgresql", "go-pgx":
			return "postgresql"
		case "mysql", "go-mysql":
			return "mysql"
		case "go-pebble", "go-bbolt", "rust-redb", "duckdb":
			return s
		}
		return ""
	}
	chosen, f := family(roles["storage"]), family(id)
	return chosen != "" && f != "" && chosen != f
}
