package desktop

import (
	"fmt"
	"github.com/myparsleycat/fairy"
	"runtime"
	"syscall"
	"unsafe"
)

var user32 = syscall.NewLazyDLL("user32.dll")
var kernel32 = syscall.NewLazyDLL("kernel32.dll")
var shell32 = syscall.NewLazyDLL("shell32.dll")
var notify = shell32.NewProc("Shell_NotifyIconW")
var defWindow = user32.NewProc("DefWindowProcW")
var trayCallback = syscall.NewCallback(trayProc)
var currentTray *tray // only accessed by Fairy's UI thread
const trayMessage = 0x8000 + 105

type winClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Name                         *uint16
	IconSmall                          uintptr
}
type notifyData struct {
	Size                uint32
	Window              uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, StateMask    uint32
	Info                [256]uint16
	Version             uint32
	InfoTitle           [64]uint16
	InfoFlags           uint32
	GUID                [16]byte
	BalloonIcon         uintptr
}
type tray struct {
	window, instance, icon    uintptr
	ownsIcon, ready, menuOpen bool
	taskbar                   uint32
	name                      *uint16
	data                      notifyData
	show, failed              func()
	menu                      func() []fairy.MenuItem
}

func wide(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func Message(title, text string) {
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(wide(text))), uintptr(unsafe.Pointer(wide(title))), 0x10)
}
func newTray(icon []byte, show, failed func(), menu func() []fairy.MenuItem) (*tray, error) {
	t := &tray{show: show, failed: failed, menu: menu, name: wide("AI.Gateway.Tray.M22")}
	t.instance, _, _ = kernel32.NewProc("GetModuleHandleW").Call(0)
	t.taskbar = uint32(call1(user32.NewProc("RegisterWindowMessageW"), uintptr(unsafe.Pointer(wide("TaskbarCreated")))))
	if len(icon) > 0 {
		t.icon, _, _ = user32.NewProc("CreateIconFromResourceEx").Call(uintptr(unsafe.Pointer(&icon[0])), uintptr(len(icon)), 1, 0x30000, 32, 32, 0)
		runtime.KeepAlive(icon)
		t.ownsIcon = t.icon != 0
	}
	if t.icon == 0 {
		t.icon, _, _ = user32.NewProc("LoadIconW").Call(0, 32512)
	}
	wc := winClass{Size: uint32(unsafe.Sizeof(winClass{})), Proc: trayCallback, Instance: t.instance, Name: t.name}
	r, _, err := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
	if r == 0 {
		if t.ownsIcon {
			user32.NewProc("DestroyIcon").Call(t.icon)
		}
		return nil, fmt.Errorf("tray window class: %w", err)
	}
	currentTray = t
	t.window, _, err = user32.NewProc("CreateWindowExW").Call(0x80, uintptr(unsafe.Pointer(t.name)), uintptr(unsafe.Pointer(wide("AI Gateway Tray"))), 0, 0, 0, 0, 0, 0, 0, t.instance, 0)
	if t.window == 0 {
		t.close()
		return nil, fmt.Errorf("tray window: %w", err)
	}
	t.data = notifyData{Size: uint32(unsafe.Sizeof(notifyData{})), Window: t.window, ID: 1, Flags: 1 | 2 | 4, Callback: trayMessage, Icon: t.icon}
	copy(t.data.Tip[:], syscall.StringToUTF16("AI Gateway — local gateway"))
	if !t.add() {
		t.close()
		return nil, fmt.Errorf("Windows notification area unavailable")
	}
	return t, nil
}
func call1(p *syscall.LazyProc, a uintptr) uintptr { r, _, _ := p.Call(a); return r }
func (t *tray) add() bool {
	r, _, _ := notify.Call(0, uintptr(unsafe.Pointer(&t.data)))
	t.ready = r != 0
	return t.ready
}

// Update the same icon geometry with new colors. Keep the old handle until
// Shell_NotifyIcon has accepted the replacement; Explorer recovery reuses data.
func (t *tray) setIcon(png []byte) bool {
	h := createIcon(png)
	if h == 0 {
		return false
	}
	next := t.data
	next.Flags = 2 // NIF_ICON only
	next.Icon = h
	if t.ready {
		r, _, _ := notify.Call(1, uintptr(unsafe.Pointer(&next)))
		if r == 0 {
			destroyIcon(h)
			return false
		}
	}
	old, owned := t.icon, t.ownsIcon
	t.icon, t.ownsIcon, t.data.Icon = h, true, h
	if owned {
		destroyIcon(old)
	}
	return true
}
func (t *tray) tip(s string) {
	if !t.ready {
		return
	}
	clear(t.data.Tip[:])
	u := syscall.StringToUTF16(s)
	if len(u) > 128 {
		u = u[:127]
		u = append(u, 0)
	}
	copy(t.data.Tip[:], u)
	notify.Call(1, uintptr(unsafe.Pointer(&t.data)))
}
func (t *tray) close() {
	if t == nil {
		return
	}
	if t.ready {
		notify.Call(2, uintptr(unsafe.Pointer(&t.data)))
		t.ready = false
	}
	if t.window != 0 {
		user32.NewProc("DestroyWindow").Call(t.window)
		t.window = 0
	}
	if t.name != nil {
		user32.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(t.name)), t.instance)
	}
	if t.ownsIcon {
		user32.NewProc("DestroyIcon").Call(t.icon)
	}
	if currentTray == t {
		currentTray = nil
	}
}
func trayProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	t := currentTray
	if t != nil && hwnd == t.window {
		if msg == t.taskbar && msg != 0 {
			t.ready = false
			if !t.add() {
				t.failed()
			}
			return 0
		}
		if msg == trayMessage {
			switch uint32(lparam) {
			case 0x202, 0x203:
				t.show()
			case 0x205, 0x7b:
				if !t.menuOpen {
					t.menuOpen = true
					var pt struct{ X, Y int32 }
					r, _, _ := user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&pt)))
					if r != 0 {
						_ = fairy.ShowMenu(int(pt.X), int(pt.Y), t.menu())
					}
					t.menuOpen = false
				}
			}
			return 0
		}
	}
	r, _, _ := defWindow.Call(hwnd, uintptr(msg), wparam, lparam)
	return r
}

// Win64 ABI checks are compile-time, not a substitute for Shell/Explorer tests.
var _ [976 - unsafe.Sizeof(notifyData{})]byte
var _ [unsafe.Sizeof(notifyData{}) - 976]byte
var _ [80 - unsafe.Sizeof(winClass{})]byte
var _ [unsafe.Sizeof(winClass{}) - 80]byte
