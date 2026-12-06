package components

import (
	"debug/pe"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var names = []string{"Unsloth.exe", "Unsloth Desktop.exe", "unsloth-desktop.exe", "Hermes.exe", "Hermes Desktop.exe", "HermesDesktop.exe", "Hermes-desktop.exe"}

func executable(p string, app App) (string, error) {
	if !filepath.IsAbs(p) || strings.HasPrefix(p, `\\`) {
		return "", fmt.Errorf("local absolute path required")
	}
	p, e := filepath.EvalSymlinks(p)
	if e != nil {
		return "", e
	}
	if appName(filepath.Base(p)) != app {
		return "", fmt.Errorf("unexpected executable name")
	}
	st, e := os.Stat(p)
	if e != nil || !st.Mode().IsRegular() {
		return "", fmt.Errorf("executable unavailable")
	}
	f, e := pe.Open(p)
	if e != nil {
		return "", e
	}
	defer f.Close()
	if f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		return "", fmt.Errorf("not Windows x64")
	}
	if _, ok := f.OptionalHeader.(*pe.OptionalHeader64); !ok {
		return "", fmt.Errorf("not PE32+")
	}
	return p, nil
}
func processCandidates() ([]Candidate, error) {
	h, e := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if e != nil {
		return nil, e
	}
	defer windows.CloseHandle(h)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	e = windows.Process32First(h, &entry)
	var out []Candidate
	count := 0
	for e == nil {
		count++
		if count > 32768 {
			return nil, fmt.Errorf("process snapshot limit exceeded")
		}
		name := windows.UTF16ToString(entry.ExeFile[:])
		app := appName(name)
		if app != "" {
			p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, entry.ProcessID)
			if err != nil {
				out = append(out, Candidate{App: app, Target: name, Kind: "unresolved", Source: "running process (access denied)", Running: true})
			} else {
				buf := make([]uint16, 32768)
				n := uint32(len(buf))
				err = windows.QueryFullProcessImageName(p, 0, &buf[0], &n)
				windows.CloseHandle(p)
				if err == nil {
					out = append(out, Candidate{App: app, Target: windows.UTF16ToString(buf[:n]), Kind: "exe", Source: "running process", Running: true})
				} else {
					out = append(out, Candidate{App: app, Target: name, Kind: "unresolved", Source: "running process (path unavailable)", Running: true})
				}
			}
		}
		e = windows.Process32Next(h, &entry)
	}
	if !errors.Is(e, windows.ERROR_NO_MORE_FILES) {
		return nil, e
	}
	return out, nil
}
func Discover() Report {
	r := Report{Candidates: []Candidate{}}
	add := func(p string, app App, source string) {
		if len(r.Candidates) >= 128 {
			return
		}
		p = strings.Trim(strings.TrimSpace(p), `"`)
		if expanded, e := registry.ExpandString(p); e == nil {
			p = expanded
		}
		if p, e := executable(p, app); e == nil {
			r.Candidates = append(r.Candidates, Candidate{App: app, Target: p, Kind: "exe", Source: source})
		}
	}
	if cs, e := processCandidates(); e == nil {
		for _, c := range cs {
			if len(r.Candidates) >= 128 {
				break
			}
			r.Candidates = append(r.Candidates, c)
		}
	} else {
		r.Warnings = append(r.Warnings, "Process snapshot: "+e.Error())
	}
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
			for _, name := range names {
				k, e := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\App Paths\`+name, registry.QUERY_VALUE|view)
				if e == nil {
					p, _, e := k.GetStringValue("")
					k.Close()
					if e == nil {
						add(p, appName(name), "App Paths")
					}
				}
			}
			k, e := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\Uninstall`, registry.ENUMERATE_SUB_KEYS|view)
			if e != nil {
				continue
			}
			subs, _ := k.ReadSubKeyNames(4096)
			k.Close()
			for _, sub := range subs {
				k, e := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\Uninstall\`+sub, registry.QUERY_VALUE|view)
				if e != nil {
					continue
				}
				name, _, _ := k.GetStringValue("DisplayName")
				loc, _, _ := k.GetStringValue("InstallLocation")
				k.Close()
				app := displayApp(name)
				if app != "" && loc != "" {
					if p, e := registry.ExpandString(loc); e == nil {
						loc = p
					}
					for _, exe := range names {
						if appName(exe) == app {
							add(filepath.Join(loc, exe), app, "Uninstall / InstallLocation")
						}
					}
				}
			}
		}
	}
	// Bounded discovery: no recursive drive scans. Registered paths outrank guesses.
	for _, root := range []string{os.Getenv("LOCALAPPDATA"), os.Getenv("ProgramFiles"), os.Getenv("ProgramW6432")} {
		if root == "" {
			continue
		}
		for _, dir := range []string{"Unsloth", "Unsloth Desktop", "Unsloth Studio (Desktop)", "Hermes", "Hermes Desktop", "Programs/Unsloth", "Programs/Hermes", "Programs/Unsloth Desktop", "Programs/Hermes Desktop"} {
			for _, name := range names {
				add(filepath.Join(root, filepath.FromSlash(dir), name), appName(name), "standard directory")
			}
		}
	}
	r.Candidates = normalize(r.Candidates)
	r.Warnings = append(r.Warnings, "MSIX: use the manually verified AppsFolder AUMID if no executable is discovered. File identity is not Authenticode verification.")
	return r
}
func IsRunning(c Candidate) (bool, error) {
	cs, e := processCandidates()
	if e != nil {
		return false, e
	}
	for _, p := range cs {
		if p.App == c.App {
			return true, nil
		}
	}
	return false, nil
}
func Open(c Candidate) error {
	// A new launch is never inferred from discovery; the caller explicitly chose it.
	c, e := CheckUserTarget(c.App, c.Target)
	if e != nil {
		return e
	}
	if busy, e := IsRunning(c); e != nil {
		return e
	} else if busy {
		return fmt.Errorf("component already running; use existing instance")
	}
	if c.Kind == "aumid" {
		p, e := syscall.UTF16PtrFromString(c.Target)
		if e != nil {
			return e
		}
		verb, _ := syscall.UTF16PtrFromString("open")
		r, _, _ := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteW").Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(p)), 0, 0, 1)
		if r <= 32 {
			return fmt.Errorf("AppsFolder activation failed (%d)", r)
		}
		return nil
	}
	p, e := executable(c.Target, c.App)
	if e != nil {
		return e
	}
	cmd := exec.Command(p)
	cmd.Dir = filepath.Dir(p)
	// No gateway keys or arbitrary inherited application settings. Preserve only
	// ordinary Windows environment entries needed by installed desktop software.
	for _, name := range []string{"SystemRoot", "WINDIR", "SystemDrive", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "PROGRAMDATA", "ProgramFiles", "ProgramFiles(x86)", "ProgramW6432", "TEMP", "TMP", "PATH", "COMSPEC", "USERNAME", "HOMEDRIVE", "HOMEPATH", "NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE", "OS"} {
		if v, ok := os.LookupEnv(name); ok {
			cmd.Env = append(cmd.Env, name+"="+v)
		}
	}
	if e = cmd.Start(); e != nil {
		return e
	}
	return cmd.Process.Release()
}
