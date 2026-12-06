package devkit

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// Package marker matching is intentionally advisory, not a TOML resolver.
func pythonPackageMention(s, name string) bool {
	for _, line := range strings.Split(s, "\n") {
		line = strings.SplitN(line, "#", 2)[0]
		for _, t := range strings.FieldsFunc(line, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' && r != '.'
		}) {
			if t == name {
				return true
			}
		}
	}
	return false
}

// Only root entries are considered. No MSBuild evaluation, script execution,
// traversal, or import resolution; XML content is read under the existing cap.
func detectWindowsProfiles(fs *os.Root, r *ProjectReport, candidates map[string]bool) error {
	f, err := fs.Open(".")
	if err != nil {
		return err
	}
	defer f.Close()
	entries, err := f.ReadDir(4097)
	if err != nil && err != io.EOF {
		return err
	}
	if len(entries) > 4096 {
		r.Notes = append(r.Notes, "Root entry limit reached; .NET/PowerShell detection skipped.")
		return nil
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	count := 0
	script := false
	module := false
	solution := false
	project := false
	for _, ent := range entries {
		name := ent.Name()
		ext := strings.ToLower(filepath.Ext(name))
		switch ext {
		case ".csproj", ".sln", ".slnx", ".ps1", ".psm1", ".psd1":
		default:
			continue
		}
		if ent.IsDir() {
			continue
		}
		count++
		if count > 64 {
			return fmt.Errorf("too many .NET/PowerShell root markers")
		}
		b, ok, e := manifestBytes(fs, name, ext == ".csproj")
		if e != nil {
			return e
		}
		if !ok {
			return fmt.Errorf("changed project marker %s", name)
		}
		r.Markers = append(r.Markers, name)
		switch ext {
		case ".csproj":
			profile, e := csProjectProfile(b)
			if e != nil {
				return fmt.Errorf("invalid C# project %s: %w", name, e)
			}
			candidates[profile] = true
			project = true
		case ".sln", ".slnx":
			solution = true
		case ".psm1", ".psd1":
			module = true
		case ".ps1":
			script = true
		}
	}
	if solution && !project {
		candidates["dotnet-project"] = true
		r.Notes = append(r.Notes, "Solution marker only; nested projects not evaluated.")
	}
	// An auxiliary build.ps1 is not evidence of a separate PowerShell project.
	if module || (script && len(candidates) == 0 && !slices.Contains(r.Markers, "index.html")) {
		candidates["powershell"] = true
	}
	return nil
}
func csProjectProfile(b []byte) (string, error) {
	d := xml.NewDecoder(bytes.NewReader(b))
	web, gui, root := false, false, false
	depth := 0
	for {
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return "", e
		}
		switch x := tok.(type) {
		case xml.Directive:
			return "", fmt.Errorf("XML directives not allowed")
		case xml.StartElement:
			depth++
			if depth > 64 {
				return "", fmt.Errorf("XML depth limit")
			}
			if depth == 1 {
				if root || x.Name.Local != "Project" {
					return "", fmt.Errorf("expected Project root")
				}
				root = true
			}
			for _, a := range x.Attr {
				if a.Name.Local == "Sdk" && strings.Contains(a.Value, "Microsoft.NET.Sdk.Web") {
					web = true
				}
			}
			if x.Name.Local == "UseWPF" || x.Name.Local == "UseWindowsForms" {
				var value string
				if e = d.DecodeElement(&value, &x); e != nil {
					return "", e
				}
				depth--
				gui = gui || strings.EqualFold(strings.TrimSpace(value), "true")
			}
		case xml.EndElement:
			depth--
		}
	}
	if !root || depth != 0 {
		return "", fmt.Errorf("incomplete project")
	}
	if web {
		return "dotnet-web", nil
	}
	if gui {
		return "dotnet-gui", nil
	}
	return "dotnet-project", nil
}
