package desktop

import (
	"github.com/myparsleycat/fairy"
	"path/filepath"
	"runtime"
	"unsafe"
)

// All palette access is on Fairy's single UI thread, as with the existing
// presentation helpers. No palette state crosses into the Core or IPC.
var ink, dim, accent, border, paper, surface, alert, hover, selected, focus, selection fairy.Color
var palette theme

func applyPalette(t theme) {
	palette = t
	ink, dim, accent, border, paper, surface, alert = fairy.Hex(t.Ink), fairy.Hex(t.Dim), fairy.Hex(t.Accent), fairy.Hex(t.Border), fairy.Hex(t.Paper), fairy.Hex(t.Surface), fairy.Hex(t.Alert)
	hover, selected, focus, selection = fairy.Hex(t.Hover), fairy.Hex(t.Selected), fairy.Hex(t.Focus), fairy.Hex(t.Selection)
}
func themedInput(value string, change func(string)) *fairy.El {
	e := fairy.Input(value, change)
	if palette.ID == "default" {
		return e
	}
	return e.Color(ink).Fill(paper).CaretColor(ink).SelectionColor(selection).PlaceholderColor(dim).FocusBorder(focus).FocusRing(2, focus)
}
func createIcon(png []byte) uintptr {
	if len(png) == 0 {
		return 0
	}
	h, _, _ := user32.NewProc("CreateIconFromResourceEx").Call(uintptr(unsafe.Pointer(&png[0])), uintptr(len(png)), 1, 0x30000, 32, 32, 0)
	runtime.KeepAlive(png)
	return h
}
func destroyIcon(h uintptr) {
	if h != 0 {
		user32.NewProc("DestroyIcon").Call(h)
	}
}
func (a *desktop) setWindowIcon(png []byte) bool {
	h := createIcon(png)
	if h == 0 {
		return false
	}
	send := user32.NewProc("SendMessageW")
	send.Call(a.window.HWND(), 0x0080, 1, h)
	send.Call(a.window.HWND(), 0x0080, 0, h)
	destroyIcon(a.windowIcon)
	a.windowIcon = h
	return true
}
func (a *desktop) setTheme(t theme) {
	if a.appearance.ID == t.ID && a.appearanceNotice == "" {
		return
	}
	if err := saveTheme(filepath.Dir(a.path), t.ID); err != nil {
		a.appearanceNotice = "Theme unchanged: " + err.Error()
		a.refresh()
		return
	}
	a.appearance = t
	a.appearanceNotice = "Theme saved. No restart required."
	applyPalette(t)
	a.window.SetColors(t.Dark, fairy.Hex(t.Background), ink)
	png := themeIconPNG(t)
	if !a.setWindowIcon(png) {
		a.appearanceNotice += " Failed to update window icon."
	}
	if a.tray != nil && !a.tray.setIcon(png) {
		a.appearanceNotice += " Failed to update tray icon."
	}
	a.refresh()
}
func (a *desktop) appearancePage() *fairy.El {
	nodes := []*fairy.El{heading("Appearance"), small("The theme is applied immediately, even while the gateway is running. Model settings and keys are unchanged."), small("Selected theme: " + a.appearance.Name)}
	for _, t := range themes {
		t := t
		mode := "Light"
		if t.Dark {
			mode = "Dark"
		}
		if t.ID == "default" {
			mode = "Original palette"
		} else if t.ID == "porcelain" {
			mode = "Light · default"
		}
		swatches := []*fairy.El{}
		for _, c := range []uint32{t.Background, t.Surface, t.Paper, t.Ink, t.Accent, t.Selected} {
			swatches = append(swatches, fairy.Col().W(24).H(20).Fill(fairy.Hex(c)).Border(1, border).Radius(3))
		}
		label := "Apply"
		enabled := t.ID != a.appearance.ID
		if !enabled {
			label = "Selected"
			if a.appearanceNotice != "" && a.appearanceNotice != "Theme saved. No restart required." {
				label, enabled = "Apply again", true
			}
		}
		nodes = append(nodes, panel(text(t.Name).Weight(600), small(mode), fairy.Row(swatches...).Gap(4), btn(label, enabled, func() { a.setTheme(t) })))
	}
	if a.appearanceNotice != "" {
		nodes = append(nodes, small(a.appearanceNotice))
	}
	return fairy.Col(nodes...).Gap(12).WFull()
}
