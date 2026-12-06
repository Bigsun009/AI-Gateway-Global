package devkit

import (
	"aigateway/internal/durable"
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// Advice is advisory data, never execution authority.
//
//go:embed recommendations.json
var seedAdvice []byte

type Advice struct {
	ID             string   `json:"id"`
	Profiles       []string `json:"profiles"`
	Condition      string   `json:"condition"`
	Recommendation string   `json:"recommendation"`
	Exception      string   `json:"exception"`
	Checks         string   `json:"checks"`
	Sources        []string `json:"sources"`
	Reviewed       string   `json:"reviewed"`
}
type adviceDB struct {
	Schema int      `json:"schema"`
	Rules  []Advice `json:"rules"`
}

const adviceLimit = 256 << 10

func stateReadPath(root, name string) (string, error) {
	old, e := legacyLayout(root)
	if e != nil {
		return "", e
	}
	if old {
		return filepath.Join(root, name), nil
	}
	p := root
	for _, part := range []string{"Data", "Registry"} {
		p = filepath.Join(p, part)
		if e = dir(p); e != nil {
			return "", e
		}
	}
	return filepath.Join(p, name), nil
}
func readState(root, name string, n int64) ([]byte, error) {
	p, e := stateReadPath(root, name)
	if e != nil {
		return nil, e
	}
	return read(p, n)
}
func writeState(root, name string, b []byte) error {
	return writeStateWithTemp(root, name, b, false)
}

// Caller must hold a cross-process lock for the entire mutation. A fixed
// pending name bounds crash residue to one file per metadata record.
func writeStateLocked(root, name string, b []byte) error {
	return writeStateWithTemp(root, name, b, true)
}
func writeStateWithTemp(root, name string, b []byte, locked bool) error {
	p, e := statePath(root, name)
	if e != nil {
		return e
	}
	if e = regular(p); e != nil && !os.IsNotExist(e) {
		return e
	}
	var f *os.File
	if locked {
		pending := p + ".pending"
		if e = regular(pending); e == nil {
			if e = os.Remove(pending); e != nil {
				return e
			}
		} else if !os.IsNotExist(e) {
			return e
		}
		f, e = os.OpenFile(pending, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	} else {
		f, e = os.CreateTemp(filepath.Dir(p), ".update-")
	}
	if e != nil {
		return e
	}
	temp := f.Name()
	defer os.Remove(temp)
	defer f.Close()
	if _, e = f.Write(b); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = durable.ReplaceFile(temp, p); e != nil {
		return e
	}
	return durable.SyncDir(filepath.Dir(p))
}
func decodeStrict(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	if d.Decode(new(any)) != io.EOF {
		return fmt.Errorf("trailing data")
	}
	return nil
}
func safeText(s string, n int) bool {
	if len(s) == 0 || len(s) > n || !utf8.ValidString(s) || strings.TrimSpace(s) == "" {
		return false
	}
	for _, r := range s {
		if r < 32 || r == 127 {
			return false
		}
	}
	return true
}
func httpsURL(s string) bool {
	u, e := url.Parse(s)
	return e == nil && len(s) <= 2048 && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}
func parseAdvice(b []byte) (adviceDB, error) {
	var d adviceDB
	if len(b) > adviceLimit {
		return d, fmt.Errorf("recommendations too large")
	}
	if e := decodeStrict(b, &d); e != nil {
		return d, e
	}
	if d.Schema != 1 || len(d.Rules) < 1 || len(d.Rules) > 128 {
		return d, fmt.Errorf("invalid recommendation database")
	}
	ids := map[string]bool{}
	ps := map[string]bool{}
	for _, p := range profiles {
		ps[p.ID] = true
	}
	for _, r := range d.Rules {
		if !valid(r.ID) || ids[r.ID] || len(r.Profiles) > 32 || len(r.Sources) > 8 || !safeText(r.Condition, 1024) || !safeText(r.Recommendation, 2048) || !safeText(r.Exception, 2048) || !safeText(r.Checks, 2048) {
			return d, fmt.Errorf("invalid recommendation %q", r.ID)
		}
		ids[r.ID] = true
		if _, e := time.Parse("2006-01-02", r.Reviewed); e != nil {
			return d, e
		}
		for _, p := range r.Profiles {
			if !ps[p] {
				return d, fmt.Errorf("unknown recommendation profile")
			}
		}
		for _, s := range r.Sources {
			if !httpsURL(s) {
				return d, fmt.Errorf("invalid source URL")
			}
		}
	}
	return d, nil
}
func Recommendations(root string, selected []string) ([]Advice, error) {
	b, e := readState(root, "Recommendations.json", adviceLimit)
	if os.IsNotExist(e) {
		b = seedAdvice
	} else if e != nil {
		return nil, e
	}
	d, e := parseAdvice(b)
	if e != nil {
		return nil, e
	}
	out := []Advice{}
	// Full read is local CLI only; per-profile MCP replies stay bounded.
	limit := 16
	if len(selected) == 1 && selected[0] == "*" {
		limit = 128
	}
	m := map[string]bool{}
	for _, p := range selected {
		m[p] = true
	}
	for _, r := range d.Rules {
		match := len(r.Profiles) == 0 || (len(selected) == 1 && selected[0] == "*")
		for _, p := range r.Profiles {
			match = match || m[p]
		}
		if match {
			out = append(out, r)
			if len(out) == limit {
				break
			}
		}
	}
	return out, nil
}
func ImportRecommendations(root, path, sha string) error {
	if !digest(sha) {
		return fmt.Errorf("expected SHA-256 required")
	}
	b, e := read(path, adviceLimit)
	if e != nil {
		return e
	}
	if fmt.Sprintf("%x", sha256.Sum256(b)) != sha {
		return fmt.Errorf("recommendation digest mismatch")
	}
	if _, e = parseAdvice(b); e != nil {
		return e
	}
	return writeState(root, "Recommendations.json", b)
}
