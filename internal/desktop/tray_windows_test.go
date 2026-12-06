package desktop

import (
	"bytes"
	"image/png"
	"testing"
	"unsafe"
)

func TestNativeTrayLayout(t *testing.T) {
	var n notifyData
	var c winClass
	if unsafe.Sizeof(n) != 976 || unsafe.Offsetof(n.Window) != 8 || unsafe.Offsetof(n.Icon) != 32 || unsafe.Offsetof(n.GUID) != 952 || unsafe.Sizeof(c) != 80 {
		t.Fatalf("unexpected Windows x64 structures: %d %d", unsafe.Sizeof(n), unsafe.Sizeof(c))
	}
	if im, e := png.Decode(bytes.NewReader(iconPNG())); e != nil || im.Bounds().Dx() != 32 || im.Bounds().Dy() != 32 {
		t.Fatal("invalid icon", e)
	}
}
