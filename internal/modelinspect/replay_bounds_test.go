package modelinspect

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func fixtureZIP64(t *testing.T, b []byte) []byte {
	t.Helper()
	if len(b) < 22 {
		t.Fatal("bad fixture")
	}
	old := b[len(b)-22:]
	u16 := binary.LittleEndian.Uint16
	u32 := binary.LittleEndian.Uint32
	if u32(old) != zipEOCDSignature {
		t.Fatal("bad end")
	}
	end := make([]byte, 56)
	binary.LittleEndian.PutUint32(end, zip64EOCDSignature)
	binary.LittleEndian.PutUint64(end[4:], 44)
	binary.LittleEndian.PutUint16(end[12:], 45)
	binary.LittleEndian.PutUint16(end[14:], 45)
	count := uint64(u16(old[10:]))
	binary.LittleEndian.PutUint64(end[24:], count)
	binary.LittleEndian.PutUint64(end[32:], count)
	binary.LittleEndian.PutUint64(end[40:], uint64(u32(old[12:])))
	binary.LittleEndian.PutUint64(end[48:], uint64(u32(old[16:])))
	loc := make([]byte, 20)
	binary.LittleEndian.PutUint32(loc, zip64LocatorSignature)
	binary.LittleEndian.PutUint64(loc[8:], uint64(len(b)-22))
	binary.LittleEndian.PutUint32(loc[16:], 1)
	trailer := append([]byte(nil), old...)
	binary.LittleEndian.PutUint16(trailer[8:], 0xffff)
	binary.LittleEndian.PutUint16(trailer[10:], 0xffff)
	binary.LittleEndian.PutUint32(trailer[12:], 0xffffffff)
	binary.LittleEndian.PutUint32(trailer[16:], 0xffffffff)
	return append(append(append(append([]byte(nil), b[:len(b)-22]...), end...), loc...), trailer...)
}
func TestPackageZip64StrictPreflight(t *testing.T) {
	p, _ := createInspectionFixture(t, []byte("abc"), []byte("abc"))
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	b = fixtureZIP64(t, b)
	if e = os.WriteFile(p, b, 0600); e != nil {
		t.Fatal(e)
	}
	r, e := NewApp().ReplayOModel(p)
	if e != nil || r.Verdict != ReplayIntact {
		t.Fatalf("valid ZIP64: %+v %v", r, e)
	}
	bad := append([]byte(nil), b...)
	off := len(b) - 22 - 20 - 56
	binary.LittleEndian.PutUint64(bad[off+24:], 1<<40)
	binary.LittleEndian.PutUint64(bad[off+32:], 1<<40)
	if _, _, _, e = packageZIP(context.Background(), bytes.NewReader(bad), int64(len(bad))); !errors.Is(e, ErrInspectionLimit) {
		t.Fatalf("unbounded preallocation: %v", e)
	}
	// A forged small count must not allow a longer central directory.
	bad = append([]byte(nil), b...)
	binary.LittleEndian.PutUint64(bad[off+24:], 1)
	binary.LittleEndian.PutUint64(bad[off+32:], 1)
	if _, _, _, e = packageZIP(context.Background(), bytes.NewReader(bad), int64(len(bad))); e == nil {
		t.Fatal("forged count accepted")
	}
}
func TestPackagePreflightEntryLimit(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i <= maxPackageEntries; i++ {
		if _, e := z.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("payload/%d", i), Method: zip.Store}); e != nil {
			t.Fatal(e)
		}
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	if _, _, _, e := packageZIP(context.Background(), bytes.NewReader(b.Bytes()), int64(b.Len())); !errors.Is(e, ErrInspectionLimit) {
		t.Fatalf("entry limit %v", e)
	}
}
func TestPackageCancellationAtEachHashPhase(t *testing.T) {
	p, _ := createInspectionFixture(t, bytes.Repeat([]byte("x"), 4096), bytes.Repeat([]byte("x"), 4096))
	for _, phase := range []string{"container_initial", "payload_hash", "container_final"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			seen := false
			r, e := InspectModelFile(ctx, p, "", func(v InspectionProgress) {
				if v.Bytes <= 0 || v.Bytes > v.Total {
					t.Fatal(v)
				}
				if v.Phase == phase {
					seen = true
					cancel()
				}
			})
			if !seen || !errors.Is(e, context.Canceled) || r.Package != nil {
				t.Fatalf("cancel %v %+v %v", seen, r, e)
			}
		})
	}
}
func TestPackageActualProgress(t *testing.T) {
	p, sha := createInspectionFixture(t, []byte("abc"), []byte("abc"))
	st, e := os.Stat(p)
	if e != nil {
		t.Fatal(e)
	}
	done := map[string]int64{}
	r, e := InspectModelFile(context.Background(), p, sha, func(v InspectionProgress) {
		if v.Bytes < done[v.Phase] || v.Bytes > v.Total {
			t.Fatal(v)
		}
		done[v.Phase] = v.Bytes
	})
	if e != nil || r.Package.Verdict != ReplayIntact {
		t.Fatalf("%+v %v", r, e)
	}
	if done["container_initial"] != st.Size() || done["container_final"] != st.Size() || done["payload_hash"] != 3 {
		t.Fatal(done)
	}
}
func TestReplayReaderStickyBudgetAndSnapshot(t *testing.T) {
	src := bytes.NewReader([]byte("0123456789"))
	r := &replayReader{ctx: context.Background(), src: src, limited: true, remaining: 4}
	p := make([]byte, 4)
	if _, e := r.ReadAt(p, 0); e != nil {
		t.Fatal(e)
	}
	if _, e := r.ReadAt(p, 0); !errors.Is(e, ErrInspectionLimit) {
		t.Fatal(e)
	}
	r.limited = false
	if _, e := r.ReadAt(p, 0); !errors.Is(e, ErrInspectionLimit) {
		t.Fatal("sticky", e)
	}
	r = &replayReader{ctx: context.Background(), src: src, suffix: []byte("56789"), start: 5, verifySnapshot: true}
	if _, e := r.ReadAt(p, 3); e != nil || string(p) != "3456" {
		t.Fatal(string(p), e)
	}
	r.suffix[0] = 'X'
	if _, e := r.ReadAt(p, 3); e == nil {
		t.Fatal("snapshot divergence not detected")
	}
	r = &replayReader{ctx: context.Background(), src: src, suffix: []byte("56789"), start: 5}
	if _, e := r.ReadAt(p, 3); e != nil || string(p) != "3456" {
		t.Fatal(string(p), e)
	}
	if n, e := r.ReadAt(p, 9); n != 1 || e != io.EOF {
		t.Fatal(n, e)
	}
}
func TestScanBoundedTraversal(t *testing.T) {
	root := t.TempDir()
	dir := root
	for i := 0; i <= maxScanDepth; i++ {
		dir = filepath.Join(dir, "a")
		if e := os.Mkdir(dir, 0700); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := scanFiles(root); !errors.Is(e, ErrInspectionLimit) {
		t.Fatalf("depth: %v", e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := scanFilesContext(ctx, root); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
func TestManifestIndexOverflow(t *testing.T) {
	p, _ := createInspectionFixture(t, []byte("abc"), []byte("abc"))
	z, e := zip.OpenReader(p)
	if e != nil {
		t.Fatal(e)
	}
	defer z.Close()
	r, e := z.File[0].Open()
	if e != nil {
		t.Fatal(e)
	}
	b, e := io.ReadAll(r)
	r.Close()
	if e != nil {
		t.Fatal(e)
	}
	b = append(b, []byte("payload.999999999999999999999999999999999999.name=bad\n")...)
	if _, e := parseFormat1Manifest(b); e == nil {
		t.Fatal("index overflow accepted")
	}
}
func TestInspectModelFileRejectsOtherFormats(t *testing.T) {
	p := filepath.Join(t.TempDir(), "directory.gguf")
	if e := os.Mkdir(p, 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := InspectModelFile(context.Background(), p, "", nil); e == nil {
		t.Fatal("directory accepted")
	}
	if _, e := InspectModelFile(context.Background(), "test.onnx", "", nil); e == nil {
		t.Fatal("other format accepted")
	}
}

func TestOperatorReportBounded(t *testing.T) {
	r := Inspection{Kind: InspectionFile, Analysis: &Analysis{Valid: true, Family: string(bytes.Repeat([]byte("я"), 512)), Components: []Component{{GGUF: &GGUFInfo{Metadata: map[string]string{"secret_tensor_array": "do not serialize"}, TensorCount: 1}}}}}
	for i := 0; i < 100; i++ {
		r.Analysis.Findings = append(r.Analysis.Findings, Finding{Warning, "TEST", string(bytes.Repeat([]byte("я"), 1024))})
	}
	r.Analysis.Findings = append(r.Analysis.Findings, Finding{Error, "LAST_ERROR", "test"})
	v := r.Report()
	if !v.Truncated || len(v.Findings) != 64 || v.FindingCount != 101 || v.Findings[0].Code != "LAST_ERROR" || len(v.Family) > 512 || len(v.Findings[1].Message) > 1024 || v.TensorCount == nil || *v.TensorCount != 1 {
		t.Fatal("bad operator report")
	}
}

// A virtual sparse ZIP64 models a >4GiB offset without allocating/writing GBs.
type sparseZIP struct {
	prefix, suffix []byte
	at, size       int64
}

func (s sparseZIP) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off >= s.size {
		return 0, io.EOF
	}
	n := int(min(int64(len(p)), s.size-off))
	clear(p[:n])
	end := off + int64(n)
	if off < int64(len(s.prefix)) {
		copy(p[:n], s.prefix[off:min(end, int64(len(s.prefix)))])
	}
	if end > s.at {
		a := max(off, s.at)
		copy(p[a-off:n], s.suffix[a-s.at:end-s.at])
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}
func TestZIP64DirectoryBeyond4GiB(t *testing.T) {
	p, _ := createInspectionFixture(t, []byte("abc"), []byte("abc"))
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	b = fixtureZIP64(t, b)
	end := len(b) - 22 - 20 - 56
	dir := int(binary.LittleEndian.Uint64(b[end+48:]))
	suffix := append([]byte(nil), b[dir:]...)
	var at int64 = 5 << 30
	zoff := end - dir
	binary.LittleEndian.PutUint64(suffix[zoff+48:], uint64(at))
	binary.LittleEndian.PutUint64(suffix[zoff+56+8:], uint64(at)+uint64(zoff))
	src := sparseZIP{b[:dir], suffix, at, at + int64(len(suffix))}
	z, _, start, e := packageZIP(context.Background(), src, src.size)
	if e != nil || start != at || len(z.File) != 2 {
		t.Fatalf("ZIP64 >4GiB: %d %v", start, e)
	}
}
func FuzzPackageDirectory(f *testing.F) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.CreateHeader(&zip.FileHeader{Name: "manifest.omf", Method: zip.Store})
	_, _ = w.Write([]byte("fixture"))
	_ = z.Close()
	f.Add(b.Bytes())
	f.Add([]byte("PK"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 1<<20 {
			t.Skip()
		}
		_, _, _, _ = packageZIP(context.Background(), bytes.NewReader(b), int64(len(b)))
	})
}
