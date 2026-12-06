package devkit

import (
	"aigateway/internal/diagnostics"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

const CheckVersionLimit = maxTotalVersions
const CheckMessageLimit = 512

type Criterion struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

type ComponentCheck struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Active  bool   `json:"active"`
	Files   int    `json:"files_verified"`
	Issue   string `json:"issue,omitempty"`
}

type CheckReport struct {
	Root       string           `json:"root"`
	Passed     bool             `json:"passed"`
	Criteria   []Criterion      `json:"criteria"`
	Workflows  []Criterion      `json:"workflows"`
	Components []ComponentCheck `json:"components"`
}

type checkManifest struct {
	Schema   int    `json:"schema"`
	PluginID string `json:"plugin_id"`
	Version  string `json:"devkit_version"`
	Platform string `json:"platform"`
	Active   int    `json:"active_package_count"`
	Packages []struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		Status  string `json:"status"`
	} `json:"packages"`
}

// CheckInstalled performs a read-only check of the selected Windows distribution.
// It does not start the plugin or any SDK tool.
func CheckInstalled(ctx context.Context, progress func(done, total int, id string)) (CheckReport, error) {
	gatewayDir, err := Root()
	if err != nil {
		return CheckReport{}, err
	}
	root, issue := locationRoot(gatewayDir)
	return checkLocation(ctx, root, issue, progress)
}

func checkLocation(ctx context.Context, root string, issue error, progress func(int, int, string)) (CheckReport, error) {
	r := CheckReport{Root: root, Passed: true, Criteria: []Criterion{}, Workflows: []Criterion{}, Components: []ComponentCheck{}}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	if issue == nil {
		issue = dir(root)
	}
	r.record("location", "Каталог DevKit доступен", issue)
	if issue != nil {
		return r, nil
	}

	m, declared, err := checkDistribution(root)
	r.record("distribution", fmt.Sprintf("DevKit %s, манифест схемы 1, Windows x64", m.Version), err)

	r.record("execution_host", "Командами SDK управляет AI Gateway", nil)
	for _, name := range []string{"AI DevKit.exe", "AI-DevKit.exe", "AI DevKit", "AI-DevKit"} {
		if _, err := os.Lstat(filepath.Join(root, name)); !os.IsNotExist(err) {
			last := &r.Criteria[len(r.Criteria)-1]
			last.Status = "warning"
			last.Message = "В корне есть прежний файл запуска DevKit. Gateway игнорирует его."
			break
		}
	}

	versions, err := Versions(ctx, root)
	if err != nil {
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		r.record("catalog", "", err)
		return r, nil
	}
	var catalogErr error
	if len(versions.Diagnostics) != 0 {
		catalogErr = fmt.Errorf("%s", strings.Join(versions.Diagnostics, " · "))
	}
	r.record("catalog", "Селекторы и каталог версий читаются", catalogErr)

	active := map[string]string{}
	verified := map[string]Manifest{}
	mismatches := 0
	for i, v := range versions.Versions {
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		item := ComponentCheck{ID: v.ID, Version: v.Version, Active: v.Active}
		if v.Active {
			active[v.ID] = v.Version
		}
		if v.Error != "" {
			item.Issue = boundMessage(v.Error)
		} else {
			checked, location, err := verifiedPath(ctx, root, v.ID, v.Version, true, false)
			if err == nil {
				item.Files = checked.Files
				if strings.EqualFold(filepath.Ext(checked.Entry), ".exe") {
					err = verifyExecutableHeader(filepath.Join(location, filepath.FromSlash(checked.Entry)))
				}
			}
			if err != nil {
				item.Issue = boundMessage(err.Error())
			} else if v.Active {
				verified[v.ID] = checked
			}
		}
		if item.Issue != "" {
			mismatches++
		}
		r.Components = append(r.Components, item)
		if progress != nil {
			progress(i+1, len(versions.Versions), v.ID)
		}
	}
	if ctx.Err() != nil {
		return r, ctx.Err()
	}
	r.checkComposition(declared, active)
	var versionsErr error
	if len(r.Components) == 0 {
		versionsErr = fmt.Errorf("версии компонентов не найдены")
	} else if mismatches > 0 {
		versionsErr = fmt.Errorf("версии с ошибками: %d из %d", mismatches, len(r.Components))
	}
	r.record("component_integrity", fmt.Sprintf("Проверены файлы и точки входа %d версий", len(r.Components)), versionsErr)

	r.workflow("go_build", verified["go"].Entry == "go/bin/go.exe", "Go SDK с go/bin/go.exe")
	r.workflow("typescript_check", filepath.Base(verified["node"].Entry) == "node.exe" &&
		verified["typescript"].Entry == "lib/tsc.js", "Node.js и TypeScript с lib/tsc.js")
	return r, nil
}

func checkDistribution(root string) (checkManifest, map[string]string, error) {
	var m checkManifest
	b, err := read(filepath.Join(root, "DevKit.json"), 1<<20)
	if err != nil {
		return m, nil, err
	}
	if err = json.Unmarshal(b, &m); err != nil {
		return checkManifest{}, nil, err
	}
	if m.Schema != 1 || m.PluginID != "ai-devkit" || m.Version != Version || m.Platform != "windows-amd64" {
		return m, nil, fmt.Errorf("требуется DevKit %s для Windows x64 с манифестом схемы 1", Version)
	}
	if m.Active < 1 || m.Active > maxComponents || len(m.Packages) > 256 {
		return m, nil, fmt.Errorf("некорректное количество компонентов")
	}
	declared := make(map[string]string, m.Active)
	for _, p := range m.Packages {
		if p.Status == "incoming_not_activated" {
			continue
		}
		if !valid(p.ID) || !valid(p.Version) || declared[p.ID] != "" {
			return m, nil, fmt.Errorf("некорректная или повторная запись в списке компонентов")
		}
		declared[p.ID] = p.Version
	}
	if len(declared) != m.Active {
		return m, nil, fmt.Errorf("список пакетов расходится с active_package_count")
	}
	return m, declared, nil
}

func (r *CheckReport) checkComposition(declared, active map[string]string) {
	if len(active) == 0 {
		r.record("active_set", "", fmt.Errorf("нет активных компонентов"))
		return
	}
	if declared == nil {
		r.record("active_set", "", fmt.Errorf("нельзя сверить состав без действительного DevKit.json"))
		return
	}
	var missing, changed []string
	for id, ver := range declared {
		if active[id] == "" {
			missing = append(missing, id)
		} else if active[id] != ver {
			changed = append(changed, id)
		}
	}
	for id := range active {
		if declared[id] == "" {
			changed = append(changed, id)
		}
	}
	sort.Strings(missing)
	sort.Strings(changed)
	switch {
	case len(missing) != 0:
		r.record("active_set", "", fmt.Errorf("нет активных компонентов: %s", strings.Join(missing, ", ")))
	case len(changed) != 0:
		r.Criteria = append(r.Criteria, Criterion{"active_set", "warning", boundMessage("Активный состав отличается от комплекта: " + strings.Join(changed, ", "))})
	default:
		r.record("active_set", fmt.Sprintf("Активный состав совпадает с манифестом: %d", len(active)), nil)
	}
}

func verifyExecutableHeader(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return executableHeader(f)
}

func executableHeader(f *os.File) error {
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || !diagnostics.WindowsAMD64Executable(f, st.Size()) {
		return fmt.Errorf("ожидался исполняемый PE32+ для Windows x64")
	}
	return nil
}

func (r *CheckReport) record(id, message string, err error) {
	status := "pass"
	if err != nil {
		r.Passed = false
		status, message = "fail", err.Error()
	}
	r.Criteria = append(r.Criteria, Criterion{id, status, boundMessage(message)})
}

func (r *CheckReport) workflow(id string, available bool, needs string) {
	status, message := "unavailable", "Требуется: "+needs
	if available {
		status, message = "available", needs
	}
	r.Workflows = append(r.Workflows, Criterion{id, status, message})
}

func boundMessage(message string) string {
	message = strings.ToValidUTF8(message, "�")
	if len(message) <= CheckMessageLimit {
		return message
	}
	i := CheckMessageLimit - len("…")
	for !utf8.RuneStart(message[i]) {
		i--
	}
	return message[:i] + "…"
}
