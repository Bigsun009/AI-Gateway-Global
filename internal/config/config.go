package config

import (
	"aigateway/internal/components"
	"aigateway/internal/toolpolicy"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const ChatAlias = "AI Gateway"

// LegacyChatAlias is accepted on public ingress only, never advertised.
const LegacyChatAlias = "gateway-chat"

func IsChatAlias(id string) bool { return id == ChatAlias || id == LegacyChatAlias }

const AgentAlias = "gateway-hermes"
const UnslothMarker = "REPLACE_WITH_EXACT_UNSLOTH_MODEL_ID"
const HermesMarker = "REPLACE_WITH_EXACT_HERMES_MODEL_ID"

type Endpoint struct {
	BaseURL string `json:"base_url"`
	KeyEnv  string `json:"key_env"`
	Model   string `json:"model"`
}
type Config struct {
	Version         int                `json:"version"`
	Listen          string             `json:"listen"`
	UIKeyEnv        string             `json:"ui_key_env"`
	InferenceKeyEnv string             `json:"inference_key_env"`
	Unsloth         Endpoint           `json:"unsloth"`
	Hermes          Endpoint           `json:"hermes"`
	InferenceModels []string           `json:"inference_models"`
	TimeoutSeconds  int                `json:"timeout_seconds"`
	MSYS2Root       string             `json:"msys2_root"`
	ProtectedKeys   string             `json:"protected_keys,omitempty"`
	UnslothLaunch   string             `json:"unsloth_launch,omitempty"`
	HermesLaunch    string             `json:"hermes_launch,omitempty"`
	AutoLaunch      bool               `json:"auto_launch,omitempty"`
	ToolLimits      *toolpolicy.Limits `json:"tool_limits,omitempty"`
	HostRAMFloorMiB uint32             `json:"host_ram_floor_mib,omitempty"`
}
type Runtime struct {
	Config
	UIKey, InferenceKey, UnslothKey, HermesKey string
}

// v2 makes both legacy-named storage slots optional. Names are preserved for
// existing AGP/DPAPI clients; roles, not application brands, determine execution.
// v1 remains exactly the original mandatory two-provider contract.
func (c Config) ModelEnabled() bool { return c.Version != 2 || c.Unsloth.BaseURL != "" }
func (c Config) AgentEnabled() bool { return c.Version != 2 || c.Hermes.BaseURL != "" }

func (r Runtime) Timeout() time.Duration { return time.Duration(r.TimeoutSeconds) * time.Second }
func Read(path string) (Config, error) {
	f, e := os.Open(path)
	if e != nil {
		return Config{}, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 65537))
	if e != nil {
		return Config{}, e
	}
	if len(b) > 65536 {
		return Config{}, fmt.Errorf("config exceeds 64 KiB")
	}
	return Decode(b)
}

func Decode(b []byte) (Config, error) {
	if len(b) > 65536 {
		return Config{}, fmt.Errorf("config exceeds 64 KiB")
	}
	if err := checkConfigKeys(b); err != nil {
		return Config{}, err
	}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b, &fields); err != nil {
		return Config{}, err
	}
	for k, v := range fields {
		if strings.EqualFold(k, "host_ram_floor_mib") && string(v) == "null" {
			return Config{}, fmt.Errorf("host_ram_floor_mib cannot be null")
		}
	}
	var c Config
	if e := d.Decode(&c); e != nil {
		return Config{}, e
	}
	var extra any
	if e := d.Decode(&extra); e != io.EOF {
		return Config{}, fmt.Errorf("expected one config object")
	}
	if err := c.ValidateResourcePolicy(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// Load uses the protected Windows key envelope when present; legacy configs use environment variables.
func Load(path string) (Runtime, error) {
	c, err := Read(path)
	if err != nil {
		return Runtime{}, err
	}
	return Resolve(c)
}
func Resolve(c Config) (Runtime, error) {
	if c.ProtectedKeys == "" {
		return Validate(c, os.Getenv)
	}
	keys, err := Unprotect(c.ProtectedKeys)
	if err != nil {
		return Runtime{}, err
	}
	return Validate(c, func(k string) string { return keys[k] })
}
func port(s string) (int, error) {
	p, e := strconv.Atoi(s)
	if e != nil || p < 1 || p > 65535 {
		return 0, fmt.Errorf("invalid port")
	}
	return p, nil
}
func loopback(s string) bool { return s == "127.0.0.1" || s == "::1" }
func endpoint(e Endpoint) (int, error) {
	u, err := url.Parse(e.BaseURL)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || u.Path != "/v1" || !loopback(u.Hostname()) {
		return 0, fmt.Errorf("endpoint must be literal loopback HTTP URL ending /v1")
	}
	return port(u.Port())
}
func validModel(m string) bool {
	return m != "" && len(m) <= 512 && strings.TrimSpace(m) == m && !strings.ContainsAny(m, "\r\n\x00") && !IsChatAlias(m) && m != AgentAlias
}
func Validate(c Config, env func(string) string) (Runtime, error) {
	var r Runtime
	r.Config = c
	if err := c.ValidateResourcePolicy(); err != nil {
		return r, err
	}
	if c.Version != 1 && c.Version != 2 {
		return r, fmt.Errorf("unsupported config version")
	}
	host, p, err := net.SplitHostPort(c.Listen)
	if err != nil || !loopback(host) {
		return r, fmt.Errorf("listen must be literal loopback host:port")
	}
	lp, err := port(p)
	if err != nil {
		return r, err
	}
	if !c.ModelEnabled() && !c.AgentEnabled() {
		return r, fmt.Errorf("at least one execution provider required")
	}
	ports := map[int]bool{lp: true}
	for _, v := range []struct {
		enabled  bool
		name     string
		endpoint Endpoint
		launch   string
	}{
		{c.ModelEnabled(), "model provider", c.Unsloth, c.UnslothLaunch},
		{c.AgentEnabled(), "agent provider", c.Hermes, c.HermesLaunch},
	} {
		if !v.enabled {
			if v.launch != "" {
				return r, fmt.Errorf("disabled %s cannot launch", v.name)
			}
			if v.endpoint.Model != "" && !validModel(v.endpoint.Model) {
				return r, fmt.Errorf("invalid dormant model ID")
			}
			continue
		}
		p, e := endpoint(v.endpoint)
		if e != nil {
			return r, fmt.Errorf("%s: %w", v.name, e)
		}
		if ports[p] {
			return r, fmt.Errorf("enabled ports must differ (loop prevention)")
		}
		ports[p] = true
		if !validModel(v.endpoint.Model) {
			return r, fmt.Errorf("invalid upstream model ID")
		}
	}
	if c.TimeoutSeconds < 5 || c.TimeoutSeconds > 1800 {
		return r, fmt.Errorf("timeout_seconds must be 5..1800")
	}
	if len(c.InferenceModels) > 32 || (c.ModelEnabled() && len(c.InferenceModels) < 1) {
		return r, fmt.Errorf("1..32 inference_models required for enabled model provider")
	}
	seen := map[string]bool{}
	for _, m := range c.InferenceModels {
		if !validModel(m) || seen[m] {
			return r, fmt.Errorf("invalid/duplicate inference model ID")
		}
		seen[m] = true
	}
	if c.ModelEnabled() && !seen[c.Unsloth.Model] {
		return r, fmt.Errorf("default chat model must be in inference_models")
	}
	for _, x := range []struct {
		app    components.App
		target string
	}{{components.Unsloth, c.UnslothLaunch}, {components.Hermes, c.HermesLaunch}} {
		if x.target != "" {
			if _, err := components.CheckUserTarget(x.app, x.target); err != nil {
				return r, fmt.Errorf("%s launch: %w", x.app, err)
			}
		}
	}
	if c.AutoLaunch && c.UnslothLaunch == "" && c.HermesLaunch == "" {
		return r, fmt.Errorf("auto_launch requires at least one approved component target")
	}
	names := []string{c.UIKeyEnv, c.InferenceKeyEnv, c.Unsloth.KeyEnv, c.Hermes.KeyEnv}
	keys := make([]string, 4)
	used := map[string]bool{}
	usedNames := map[string]bool{}
	for i, n := range names {
		if n == "" || len(n) > 128 || strings.ContainsAny(n, "=\x00\r\n ") {
			return r, fmt.Errorf("invalid secret environment variable name")
		}
		if usedNames[n] {
			return r, fmt.Errorf("duplicate key name: %s", n)
		}
		usedNames[n] = true
		v := env(n)
		if (i == 2 && !c.ModelEnabled()) || (i == 3 && !c.AgentEnabled()) {
			// Preserve a dormant credential, if supplied, but never send it.
			if v == "" {
				continue
			}
		}
		if len(v) < 1 || len(v) > 4096 || strings.ContainsAny(v, "\r\n\x00") || strings.TrimSpace(v) != v || used[v] {
			return r, fmt.Errorf("missing, invalid or reused key: %s", n)
		}
		if i < 2 && len(v) < 24 {
			return r, fmt.Errorf("gateway key must have at least 24 characters: %s", n)
		}
		keys[i] = v
		used[v] = true
	}
	r.UIKey, r.InferenceKey, r.UnslothKey, r.HermesKey = keys[0], keys[1], keys[2], keys[3]
	return r, nil
}

// WriteNew never modifies an existing configuration; the output contains only
// Config, not Runtime or its resolved bearer secrets.
func WriteNew(path string, c Config) error {
	if err := c.ValidateResourcePolicy(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	original, _ := f.Stat()
	ok := false
	defer func() {
		if !ok && original != nil {
			if current, e := os.Stat(path); e == nil && os.SameFile(original, current) {
				_ = os.Remove(path)
			}
		}
	}()
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	ok = true
	return nil
}

// A local config is small. Reject duplicate keys (including case variants
// recognized by encoding/json) and excessive nesting before decoding into it.
func checkConfigKeys(b []byte) error {
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.UseNumber()
	var walk func(int) error
	walk = func(depth int) error {
		if depth > 32 {
			return fmt.Errorf("config nesting exceeds limit")
		}
		t, err := d.Token()
		if err != nil {
			return err
		}
		switch t {
		case json.Delim('{'):
			seen := map[string]bool{}
			for d.More() {
				k, e := d.Token()
				if e != nil {
					return e
				}
				key, ok := k.(string)
				if !ok {
					return fmt.Errorf("invalid config key")
				}
				// Config schema keys are ASCII; user strings and paths are unrestricted.
				for _, r := range key {
					if r > 127 {
						return fmt.Errorf("non-ASCII config field name")
					}
				}
				key = strings.ToLower(key)
				if seen[key] {
					return fmt.Errorf("duplicate config key: %s", key)
				}
				seen[key] = true
				if e = walk(depth + 1); e != nil {
					return e
				}
			}
		case json.Delim('['):
			for d.More() {
				if e := walk(depth + 1); e != nil {
					return e
				}
			}
		default:
			return nil
		}
		_, err = d.Token()
		return err
	}
	return walk(0)
}

// Zero disables the opt-in host memory admission guard. The ceiling is a
// schema bound, not a claim about installed memory.
const MaxHostRAMFloorMiB = 1048576

func (c Config) ValidateResourcePolicy() error {
	if c.HostRAMFloorMiB > MaxHostRAMFloorMiB {
		return fmt.Errorf("host_ram_floor_mib: 0..1048576")
	}
	return toolpolicy.Effective(c.ToolLimits).Validate()
}
