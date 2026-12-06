package desktop

import (
	"aigateway/internal/durable"
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// Presentation-only roles. Porcelain is the default for new preferences.
// The legacy "default" ID is retained for Sandstone and rollback compatibility.
type theme struct {
	ID, Name                                                                                                           string
	Dark                                                                                                               bool
	Background, Paper, Surface, Ink, Dim, Accent, Border, Alert, Hover, Selected, Focus, Selection, IconBase, IconMark uint32
}

var themes = [...]theme{
	{"porcelain", "Porcelain", false, 0xf0efeb, 0xfaf9f6, 0xe7e8e4, 0x343e42, 0x58666b, 0x477975, 0xd0d5d1, 0x875019, 0xdce5df, 0xdbe8e3, 0x477975, 0xdbe8e3, 0x477975, 0xffffff},
	{"default", "Sandstone", false, 0xf1f0ec, 0xffffff, 0xf4f3ef, 0x303436, 0x666963, 0x705c40, 0xd8d6cf, 0x9a6126, 0xe4e1d8, 0xe4dfd4, 0x705c40, 0xd6e3fc, 0x3a4144, 0xdcc59e},
	{"silver-mist", "Silver Mist", false, 0xe9edf1, 0xf6f8fa, 0xdce3e9, 0x303e4d, 0x536577, 0x506d8b, 0xc6d0da, 0x875019, 0xdce5ec, 0xcfdce8, 0x506d8b, 0xcfdce8, 0x506d8b, 0xffffff},
	{"graphite", "Graphite", true, 0x25292d, 0x30363c, 0x202428, 0xdce1e5, 0xa0adb5, 0x89b9b1, 0x414a52, 0xe3bd83, 0x344044, 0x384d4e, 0x89b9b1, 0x384d4e, 0x25292d, 0x89b9b1},
	{"nordic-slate", "Nordic Slate", true, 0x293340, 0x354252, 0x232c37, 0xe1e7ee, 0xaab8ca, 0x91b2cf, 0x48576a, 0xe3bd83, 0x374555, 0x405469, 0x91b2cf, 0x405469, 0x232c37, 0x91b2cf},
}

func findTheme(id string) (theme, bool) {
	for _, t := range themes {
		if t.ID == id {
			return t, true
		}
	}
	return themes[0], false
}

const themeFile = "appearance.v1"
const themeLimit = 64

// A separate portable preference: no secrets, no changes to gateway.cfg,
// no restart or access to the Core's configuration transaction.
func loadTheme(dir string) (theme, error) {
	path := filepath.Join(dir, themeFile)
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return themes[0], nil
	}
	if err != nil {
		return themes[0], err
	}
	if !info.Mode().IsRegular() || info.Size() > themeLimit {
		return themes[0], fmt.Errorf("invalid appearance file")
	}
	f, err := os.Open(path)
	if err != nil {
		return themes[0], err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, themeLimit+1))
	if err != nil {
		return themes[0], err
	}
	if len(b) > themeLimit {
		return themes[0], fmt.Errorf("appearance file exceeds size limit")
	}
	// Preserve the user's light/dark preference when reading a M3.14.23 file.
	// No implicit write: the next explicit selection persists the new ID.
	id := strings.TrimSpace(string(b))
	switch id {
	case "white":
		id = "porcelain"
	case "gray10":
		id = "silver-mist"
	case "gray90":
		id = "graphite"
	case "gray100":
		id = "nordic-slate"
	}
	t, ok := findTheme(id)
	if !ok {
		return themes[0], fmt.Errorf("unknown theme")
	}
	return t, nil
}

func saveTheme(dir, id string) error {
	if _, ok := findTheme(id); !ok {
		return fmt.Errorf("unknown theme")
	}
	path := filepath.Join(dir, themeFile)
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("appearance file is not a regular file")
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	f, err := os.CreateTemp(dir, ".appearance-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = io.WriteString(f, id+"\n")
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return durable.ReplaceFile(f.Name(), path)
}

func rgba(v uint32) color.RGBA { return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255} }
func themeIconPNG(t theme) []byte {
	im := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			if x >= 2 && x < 30 && y >= 2 && y < 30 {
				im.SetRGBA(x, y, rgba(t.IconBase))
			}
			if x >= 7 && x <= 24 && ((y >= 8 && y <= 11) || (y >= 20 && y <= 23)) || y >= 8 && y <= 23 && x >= 14 && x <= 17 {
				im.SetRGBA(x, y, rgba(t.IconMark))
			}
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, im) // encoding to bytes.Buffer cannot fail for this fixed RGBA image
	return b.Bytes()
}
func iconPNG() []byte { return themeIconPNG(themes[0]) }

func luminance(v uint32) float64 {
	f := func(x uint32) float64 {
		c := float64(x&255) / 255
		if c <= .04045 {
			return c / 12.92
		}
		return math.Pow((c+.055)/1.055, 2.4)
	}
	return .2126*f(v>>16) + .7152*f(v>>8) + .0722*f(v)
}
func contrast(a, b uint32) float64 {
	x, y := luminance(a), luminance(b)
	return (math.Max(x, y) + .05) / (math.Min(x, y) + .05)
}
