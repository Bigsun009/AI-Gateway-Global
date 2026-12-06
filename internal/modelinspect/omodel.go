// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

var omodelAllowedRuntimes = map[string]bool{
	"llama.cpp":            true,
	"stable-diffusion.cpp": true,
	"onnxruntime":          true,
	"pytorch":              true,
	"audio.cpp":            true,
	"moss-tts.cpp":         true,
	"nemo-speech.cpp":      true,
}

func normalizeOModelRuntime(runtime string) string {
	runtime = strings.ToLower(strings.TrimSpace(runtime))

	if runtime == "crispembed" {
		return "llama.cpp"
	}
	return runtime
}

func variantRank(v string) int {
	u := strings.ToUpper(v)
	base := 10
	switch {
	case strings.Contains(u, "F32"):
		base = 100
	case strings.Contains(u, "BF16"):
		base = 95
	case strings.Contains(u, "F16") || strings.Contains(u, "FP16"):
		base = 90
	case strings.Contains(u, "Q8") || strings.Contains(u, "IQ8") || strings.Contains(u, "INT8"):
		base = 80
	case strings.Contains(u, "Q6"):
		base = 70
	case strings.Contains(u, "Q5"):
		base = 60
	case strings.Contains(u, "NVFP4") || strings.Contains(u, "MXFP4"):
		base = 55
	case strings.Contains(u, "Q4"):
		base = 50
	case strings.Contains(u, "Q3"):
		base = 40
	case strings.Contains(u, "Q2"):
		base = 30
	case u == "MAIN":
		base = 20
	}
	switch {
	case strings.Contains(u, "_XL"):
		base += 4
	case strings.Contains(u, "_L"):
		base += 3
	case strings.Contains(u, "_M"):
		base += 2
	case strings.Contains(u, "_S"):
		base += 1
	case strings.Contains(u, "_XS"):
		base -= 1
	}
	return base
}

func normalizeManifestToken(s, fallback string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	last := false
	for _, r := range s {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_'
		if ok {
			b.WriteRune(r)
			last = false
		} else if !last {
			b.WriteByte('-')
			last = true
		}
	}
	out := strings.Trim(b.String(), ".-_")
	if out == "" {
		out = fallback
	}
	if len(out) > 64 {
		out = strings.Trim(out[:64], ".-_")
	}
	return out
}

func validatePayloadPath(name string) error {
	if len(name) == 0 || len(name) > 128 {
		return fmt.Errorf("ZIP path должен иметь длину 1..128 символов: %q", name)
	}
	if name != filepath.ToSlash(name) || strings.Contains(name, "\\") {
		return fmt.Errorf("в ZIP path разрешён только разделитель '/': %s", name)
	}
	if !strings.HasPrefix(name, "payload/") || strings.HasSuffix(name, "/") || strings.HasPrefix(name, "/") || strings.Contains(name, ":") {
		return fmt.Errorf("недопустимый payload path: %s", name)
	}
	parts := strings.Split(name, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".") {
			return fmt.Errorf("недопустимое звено ZIP path %q в %s", part, name)
		}
		for _, r := range part {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_') {
				return fmt.Errorf("ZIP path содержит недопустимый символ %q; разрешены только ASCII A-Z a-z 0-9 . - _: %s", r, name)
			}
		}
		stem := part
		if i := strings.IndexByte(stem, '.'); i >= 0 {
			stem = stem[:i]
		}
		u := strings.ToUpper(stem)
		if isWindowsDeviceName(u) {
			return fmt.Errorf("запрещённое Windows-имя %q в %s", part, name)
		}
	}
	return nil
}

func isWindowsDeviceName(u string) bool {
	switch u {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(u) == 4 && (strings.HasPrefix(u, "COM") || strings.HasPrefix(u, "LPT")) && u[3] >= '0' && u[3] <= '9' {
		return true
	}
	return false
}

func hashReader(r io.Reader, p *Progress, phase string, buf []byte) (string, error) {
	h := sha256.New()
	for {
		n, e := r.Read(buf)
		if n > 0 {
			_, _ = h.Write(buf[:n])
			if p != nil {
				p.Add(int64(n), phase)
			}
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			return "", e
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
