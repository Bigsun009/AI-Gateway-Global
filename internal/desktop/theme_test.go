package desktop

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestThemesAndContrast(t *testing.T) {
	if len(themes) != 5 || themes[0].ID != "porcelain" {
		t.Fatal("theme contract")
	}
	seen := map[string]bool{}
	light, dark := 0, 0
	for _, v := range themes {
		if seen[v.ID] {
			t.Fatal("duplicate ID")
		}
		seen[v.ID] = true
		if c := max(contrast(v.Accent, 0xffffff), contrast(v.Accent, 0x161616)); c < 4.5 {
			t.Errorf("%s primary control contrast %.2f", v.ID, c)
		}
		if v.ID == "default" {
			continue
		}
		if v.Dark {
			dark++
		} else {
			light++
		}
		for _, p := range [][2]uint32{{v.Ink, v.Background}, {v.Ink, v.Paper}, {v.Ink, v.Surface}, {v.Ink, v.Hover}, {v.Ink, v.Selection}, {v.Dim, v.Paper}, {v.Dim, v.Surface}, {v.Dim, v.Background}, {v.Ink, v.Selected}, {v.Alert, v.Paper}, {v.IconBase, v.IconMark}, {v.Dim, v.Hover}} {
			if c := contrast(p[0], p[1]); c < 4.5 {
				t.Errorf("%s #%06x/#%06x contrast %.2f", v.ID, p[0], p[1], c)
			}
		}
	}
	if light != 2 || dark != 2 {
		t.Fatal("calm palette variants")
	}
}
func TestThemePersistence(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "gateway.cfg")
	if e := os.WriteFile(cfg, []byte("unchanged"), 0600); e != nil {
		t.Fatal(e)
	}
	if v, e := loadTheme(dir); e != nil || v.ID != "porcelain" {
		t.Fatal(v, e)
	}
	for _, v := range themes {
		if e := saveTheme(dir, v.ID); e != nil {
			t.Fatal(e)
		}
		if got, e := loadTheme(dir); e != nil || got != v {
			t.Fatal(got, e)
		}
	}
	if e := saveTheme(dir, "unsupported"); e == nil {
		t.Fatal("invalid write")
	}
	if v, e := loadTheme(dir); e != nil || v.ID != "nordic-slate" {
		t.Fatal(v, e)
	}
	if e := os.WriteFile(filepath.Join(dir, themeFile), bytes.Repeat([]byte("x"), themeLimit+1), 0600); e != nil {
		t.Fatal(e)
	}
	if v, e := loadTheme(dir); e == nil || v.ID != "porcelain" {
		t.Fatal(v, e)
	}
	if e := os.WriteFile(filepath.Join(dir, themeFile), []byte("unknown"), 0600); e != nil {
		t.Fatal(e)
	}
	if v, e := loadTheme(dir); e == nil || v.ID != "porcelain" {
		t.Fatal(v, e)
	}
	if b, e := os.ReadFile(cfg); e != nil || string(b) != "unchanged" {
		t.Fatal("modified config", e)
	}
	if files, e := os.ReadDir(dir); e != nil || len(files) != 2 {
		t.Fatal("temporary files remain", files, e)
	}
}
func TestIconGeometry(t *testing.T) {
	for _, v := range themes {
		im, e := png.Decode(bytes.NewReader(themeIconPNG(v)))
		if e != nil {
			t.Fatal(e)
		}
		if im.Bounds().Dx() != 32 || im.Bounds().Dy() != 32 {
			t.Fatal("dimensions")
		}
		for y := 0; y < 32; y++ {
			for x := 0; x < 32; x++ {
				r, g, b, a := im.At(x, y).RGBA()
				expected := uint32(0)
				opaque := false
				if x >= 2 && x < 30 && y >= 2 && y < 30 {
					expected = v.IconBase
					opaque = true
				}
				if x >= 7 && x <= 24 && ((y >= 8 && y <= 11) || (y >= 20 && y <= 23)) || y >= 8 && y <= 23 && x >= 14 && x <= 17 {
					expected = v.IconMark
					opaque = true
				}
				if (a == 65535) != opaque || uint32(r>>8)<<16|uint32(g>>8)<<8|uint32(b>>8) != expected {
					t.Fatalf("%s pixel %d,%d changed geometry/color", v.ID, x, y)
				}
			}
		}
	}
	legacy, ok := findTheme("default")
	if !ok || legacy.IconBase != 0x3a4144 || legacy.IconMark != 0xdcc59e {
		t.Fatal("legacy icon colors changed")
	}
}

func TestSandstonePaletteUnchanged(t *testing.T) {
	want := theme{"default", "Sandstone", false, 0xf1f0ec, 0xffffff, 0xf4f3ef, 0x303436, 0x666963, 0x705c40, 0xd8d6cf, 0x9a6126, 0xe4e1d8, 0xe4dfd4, 0x705c40, 0xd6e3fc, 0x3a4144, 0xdcc59e}
	if got, ok := findTheme("default"); !ok || got != want {
		t.Fatal("legacy palette changed")
	}
}

func TestLegacyThemePreference(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, themeFile)
	for old, want := range map[string]string{"default": "default", "porcelain": "porcelain", "white": "porcelain", "gray10": "silver-mist", "gray90": "graphite", "gray100": "nordic-slate"} {
		if err := os.WriteFile(path, []byte(old+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := loadTheme(dir)
		if err != nil || got.ID != want {
			t.Fatal(old, got, err)
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != old+"\n" {
			t.Fatal("implicit preference write", err)
		}
		if err := saveTheme(dir, want); err != nil {
			t.Fatal(err)
		}
		if got, err := loadTheme(dir); err != nil || got.ID != want {
			t.Fatal(got, err)
		}
	}
}
