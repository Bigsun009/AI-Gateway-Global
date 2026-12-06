package modelinspect

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"path/filepath"
	"testing"
)

func ggufHeader(t *testing.T, tensors, metadata uint64) *bytes.Buffer {
	t.Helper()
	b := bytes.NewBufferString("GGUF")
	for _, v := range []any{uint32(3), tensors, metadata} {
		if e := binary.Write(b, binary.LittleEndian, v); e != nil {
			t.Fatal(e)
		}
	}
	return b
}
func TestGGUFParserBounds(t *testing.T) {
	for _, v := range [][2]uint64{{ggufMaxTensors + 1, 0}, {0, ggufMaxMetadata + 1}} {
		b := ggufHeader(t, v[0], v[1])
		if _, e := parseGGUFSeekable(bytes.NewReader(b.Bytes()), uint64(b.Len())); !errors.Is(e, ErrGGUFLimit) {
			t.Fatal(e)
		}
	}
	b := ggufHeader(t, 0, 1)
	binary.Write(b, binary.LittleEndian, uint64(64<<20))
	if _, e := parseGGUFSeekable(bytes.NewReader(b.Bytes()), uint64(b.Len())); !errors.Is(e, io.ErrUnexpectedEOF) {
		t.Fatal(e)
	}
	r := &boundedGGUFReader{ctx: context.Background(), reader: bytes.NewReader(make([]byte, 20)), size: 20, remaining: 4}
	if _, e := r.Read(make([]byte, 5)); !errors.Is(e, ErrGGUFLimit) {
		t.Fatal(e)
	}
	if _, e := r.Seek(21, io.SeekStart); !errors.Is(e, io.ErrUnexpectedEOF) {
		t.Fatal(e)
	}
}
func TestGGUFParserCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := ParseGGUFContext(ctx, filepath.Join(t.TempDir(), "missing.gguf")); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	b := ggufHeader(t, 0, 0)
	if _, e := parseGGUFSeekableContext(ctx, bytes.NewReader(b.Bytes()), uint64(b.Len())); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}

type cancellingGGUFReader struct {
	*bytes.Reader
	cancel context.CancelFunc
}

func (r cancellingGGUFReader) Read(b []byte) (int, error) {
	n, e := r.Reader.Read(b)
	r.cancel()
	return n, e
}
func TestGGUFParserMidReadCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := ggufHeader(t, 0, 0)
	if _, e := parseGGUFSeekableContext(ctx, cancellingGGUFReader{bytes.NewReader(b.Bytes()), cancel}, uint64(b.Len())); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
func TestGGUFParserBudgetCannotResetBySeek(t *testing.T) {
	r := &boundedGGUFReader{ctx: context.Background(), reader: bytes.NewReader(make([]byte, 20)), size: 20, remaining: 4}
	if _, e := io.ReadFull(r, make([]byte, 3)); e != nil {
		t.Fatal(e)
	}
	if _, e := r.Seek(0, io.SeekStart); e != nil {
		t.Fatal(e)
	}
	if _, e := io.ReadFull(r, make([]byte, 2)); !errors.Is(e, ErrGGUFLimit) {
		t.Fatal(e)
	}
}
func TestGGUFParserDuplicateMetadataAndTruncatedSkippedArray(t *testing.T) {
	for _, duplicate := range []bool{false, true} {
		b := ggufHeader(t, 0, 1)
		if duplicate {
			b = ggufHeader(t, 0, 2)
		}
		key := []byte("test.key")
		binary.Write(b, binary.LittleEndian, uint64(len(key)))
		b.Write(key)
		if duplicate {
			binary.Write(b, binary.LittleEndian, uint32(ggufUint8))
			b.WriteByte(1)
			binary.Write(b, binary.LittleEndian, uint64(len(key)))
			b.Write(key)
			binary.Write(b, binary.LittleEndian, uint32(ggufUint8))
			b.WriteByte(2)
		} else {
			binary.Write(b, binary.LittleEndian, uint32(ggufArray))
			binary.Write(b, binary.LittleEndian, uint32(ggufInt32))
			binary.Write(b, binary.LittleEndian, uint64(10))
		}
		if _, e := parseGGUFSeekable(bytes.NewReader(b.Bytes()), uint64(b.Len())); e == nil {
			t.Fatal("invalid GGUF accepted", duplicate)
		}
	}
}
