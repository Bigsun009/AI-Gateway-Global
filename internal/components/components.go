// Package components discovers external desktop applications. Discovery is a
// read-only operation; opening a candidate always requires explicit approval.
package components

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

type App string

const (
	Unsloth App = "Unsloth"
	Hermes  App = "Hermes"
)

type Candidate struct {
	App     App    `json:"app"`
	Target  string `json:"target"`
	Kind    string `json:"kind"`
	Source  string `json:"source"`
	Running bool   `json:"running"`
}
type Report struct {
	Candidates []Candidate `json:"candidates"`
	Warnings   []string    `json:"warnings,omitempty"`
}

func appName(name string) App {
	switch strings.ToLower(name) {
	case "unsloth.exe", "unsloth desktop.exe", "unsloth-desktop.exe":
		return Unsloth
	case "hermes.exe", "hermes desktop.exe", "hermesdesktop.exe", "hermes-desktop.exe":
		return Hermes
	}
	return ""
}
func displayApp(name string) App {
	n := strings.ToLower(strings.TrimSpace(name))
	switch n {
	case "unsloth", "unsloth desktop", "unsloth studio", "unsloth studio (desktop)":
		return Unsloth
	case "hermes", "hermes desktop", "hermes agent":
		return Hermes
	}
	return ""
}
func normalize(cs []Candidate) []Candidate {
	out := make([]Candidate, 0, len(cs))
	seen := map[string]int{}
	for _, c := range cs {
		if c.App != Unsloth && c.App != Hermes || c.Target == "" {
			continue
		}
		k := string(c.App) + "\x00" + c.Kind + "\x00" + strings.ToLower(c.Target)
		if i, ok := seen[k]; ok {
			out[i].Running = out[i].Running || c.Running
			continue
		}
		seen[k] = len(out)
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].App != out[j].App {
			return out[i].App < out[j].App
		}
		if out[i].Running != out[j].Running {
			return out[i].Running
		}
		return strings.ToLower(out[i].Target) < strings.ToLower(out[j].Target)
	})
	return out
}

// CheckUserTarget permits only a named desktop executable, or a registered app
// identifier explicitly supplied by the owner. Never accept shell commands.
func CheckUserTarget(app App, target string) (Candidate, error) {
	if app != Unsloth && app != Hermes {
		return Candidate{}, fmt.Errorf("unknown component")
	}
	if len(target) > 32700 || strings.ContainsAny(target, "\x00\r\n\"") {
		return Candidate{}, fmt.Errorf("invalid target")
	}
	if strings.HasPrefix(target, "shell:AppsFolder\\") {
		id := strings.TrimPrefix(target, "shell:AppsFolder\\")
		if !validAUMID(app, id) {
			return Candidate{}, fmt.Errorf("invalid or unrelated package AUMID")
		}
		return Candidate{App: app, Target: target, Kind: "aumid", Source: "manual"}, nil
	}
	if !filepath.IsAbs(target) || appName(filepath.Base(target)) != app {
		return Candidate{}, fmt.Errorf("select the full path to the component EXE, not its installer or a command")
	}
	return Candidate{App: app, Target: filepath.Clean(target), Kind: "exe", Source: "manual"}, nil
}
func validAUMID(app App, id string) bool {
	if len(id) < 3 || len(id) > 255 || strings.Count(id, "!") != 1 || strings.HasPrefix(id, "!") || strings.HasSuffix(id, "!") {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-!", r)) {
			return false
		}
	}
	return strings.Contains(strings.ToLower(id), strings.ToLower(string(app)))
}
