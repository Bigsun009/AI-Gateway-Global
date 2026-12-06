package modelregistry

import (
	"aigateway/internal/modelinspect"
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeHeaders(t *testing.T) {
	le := binary.LittleEndian
	pe := make([]byte, 512)
	copy(pe, "MZ")
	le.PutUint32(pe[60:], 64)
	copy(pe[64:], "PE\x00\x00")
	le.PutUint16(pe[68:], 0x8664)
	le.PutUint16(pe[70:], 1)
	le.PutUint16(pe[84:], 112)
	le.PutUint16(pe[86:], 2)
	le.PutUint16(pe[88:], 0x20b)
	elf := make([]byte, 256)
	copy(elf, "\x7fELF\x02\x01\x01")
	le.PutUint16(elf[16:], 2)
	le.PutUint16(elf[18:], 62)
	le.PutUint32(elf[20:], 1)
	le.PutUint64(elf[24:], 0x400000)
	le.PutUint64(elf[32:], 64)
	le.PutUint16(elf[52:], 64)
	le.PutUint16(elf[54:], 56)
	le.PutUint16(elf[56:], 1)
	for _, tc := range []struct {
		p string
		b []byte
	}{{"windows/amd64", pe}, {"linux/amd64", elf}} {
		if e := nativeHeader(bytes.NewReader(tc.b), int64(len(tc.b)), tc.p); e != nil {
			t.Fatal(e)
		}
		for n := 0; n < 64; n++ {
			if nativeHeader(bytes.NewReader(tc.b[:n]), int64(n), tc.p) == nil {
				t.Fatal("truncated header")
			}
		}
		if nativeHeader(bytes.NewReader(tc.b), int64(len(tc.b)), "arm64") == nil {
			t.Fatal("unsupported architecture")
		}
	}
	le.PutUint16(pe[86:], 0x2002)
	if nativeHeader(bytes.NewReader(pe), int64(len(pe)), "windows/amd64") == nil {
		t.Fatal("DLL accepted")
	}
	le.PutUint16(pe[86:], 2)
	le.PutUint32(pe[60:], 0xffffffff)
	if nativeHeader(bytes.NewReader(pe), int64(len(pe)), "windows/amd64") == nil {
		t.Fatal("out of bounds PE")
	}
	le.PutUint64(elf[32:], ^uint64(0))
	if nativeHeader(bytes.NewReader(elf), int64(len(elf)), "linux/amd64") == nil {
		t.Fatal("out of bounds ELF")
	}
}
func TestRuntimeCatalogPinCapacityAndCorruption(t *testing.T) {
	d := t.TempDir()
	r, e := OpenRuntimes(d)
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(d, "runtime.exe")
	fp := modelinspect.Fingerprint{SHA256: strings.Repeat("a", 64), Size: 100}
	a, e := r.Upsert(path, "llama.cpp", fp.SHA256, fp)
	if e != nil {
		t.Fatal(e)
	}
	r, e = OpenRuntimes(d)
	if e != nil {
		t.Fatal(e)
	}
	b, e := r.Upsert(path, "llama.cpp", "", fp)
	if e != nil || a.ID != b.ID || b.ExpectedSHA256 != fp.SHA256 {
		t.Fatal(b, e)
	}
	bad := fp
	bad.SHA256 = strings.Repeat("b", 64)
	if _, e = r.Upsert(path, "llama.cpp", "", bad); e == nil {
		t.Fatal("pin ignored")
	}
	if _, e = r.Prepare(path, "audio.cpp", ""); e == nil {
		t.Fatal("role changed")
	}
	snap := r.Snapshot()
	snap.Runtimes[0].Qualification = "qualified"
	if validateRuntimes(snap) == nil {
		t.Fatal("qualification forged")
	}
	if r.Snapshot().Runtimes[0].Qualification != "not_tested" {
		t.Fatal("alias")
	}
	for i := 1; i < MaxRuntimes; i++ {
		if _, e = r.Upsert(filepath.Join(d, strings.Repeat("x", i)+".exe"), "llama.cpp", "", fp); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = r.Prepare(filepath.Join(d, "extra.exe"), "llama.cpp", ""); e == nil {
		t.Fatal("overflow accepted")
	}
	p := filepath.Join(d, runtimeFile)
	raw, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	raw[20] ^= 1
	if e = os.WriteFile(p, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = OpenRuntimes(d); e == nil {
		t.Fatal("corruption ignored")
	}
	after, _ := os.ReadFile(p)
	if !bytes.Equal(raw, after) {
		t.Fatal("catalog rewritten")
	}
}
