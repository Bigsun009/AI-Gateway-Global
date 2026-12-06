package agp

import (
	"strings"
	"testing"
)

func TestBinaryCodec(t *testing.T) {
	var e Encoder
	e.PutU32(42)
	e.PutString("Данные")
	e.PutBool(true)
	b, err := e.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	d := Decode(b)
	if d.U32() != 42 || d.String(32) != "Данные" || !d.Bool() || d.End() != nil {
		t.Fatal("roundtrip")
	}
	for _, tc := range []struct {
		name string
		data []byte
		read func(*Decoder)
	}{
		{"truncated", []byte{0, 0, 0}, func(d *Decoder) { d.U32() }},
		{"oversize", []byte{255, 255, 255, 255}, func(d *Decoder) { d.String(32) }},
		{"utf8", []byte{0, 0, 0, 1, 255}, func(d *Decoder) { d.String(32) }},
		{"bool", []byte{0, 0, 0, 2}, func(d *Decoder) { d.Bool() }},
		{"trailing", []byte{1}, func(d *Decoder) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := Decode(tc.data)
			tc.read(&d)
			if d.End() == nil {
				t.Fatal("bad record accepted")
			}
		})
	}
}
func TestBinaryEncoderBound(t *testing.T) {
	var e Encoder
	e.PutString(strings.Repeat("a", MaxPayload-4))
	b, err := e.Bytes()
	if err != nil || len(b) != MaxPayload {
		t.Fatal(len(b), err)
	}
	e.PutBool(true)
	if b, err = e.Bytes(); err == nil || b != nil {
		t.Fatal("oversize encoded")
	}
	var f Encoder
	f.PutString("\xff")
	if _, err = f.Bytes(); err == nil {
		t.Fatal("invalid UTF-8 encoded")
	}
}

func TestBinaryCodecExtended(t *testing.T) {
	var e Encoder
	e.PutU64(^uint64(0))
	e.PutBytes([]byte{0, 255, 1})
	e.PutU32(2)
	b, err := e.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	d := Decode(b)
	if d.U64() != ^uint64(0) || string(d.Bytes(3)) != string([]byte{0, 255, 1}) || d.Count(2) != 2 || d.End() != nil {
		t.Fatal("extended roundtrip")
	}
	for _, f := range []func(*Decoder){func(d *Decoder) { d.U64() }, func(d *Decoder) { d.Bytes(0) }, func(d *Decoder) { d.Count(1) }, func(d *Decoder) { d.Require(false, "invalid") }} {
		d := Decode([]byte{0, 0, 0, 2, 1})
		f(&d)
		if d.End() == nil {
			t.Fatal("invalid extended field accepted")
		}
	}
}
