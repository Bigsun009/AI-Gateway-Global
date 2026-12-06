package agp

import (
	"encoding/binary"
	"fmt"
	"unicode/utf8"
)

// Encoder is the shared bounded binary representation for fixed-schema
// control messages. Schema and field order belong to the calling component.
// A zero value is ready for use; a failed encode never yields a payload.
type Encoder struct {
	b   []byte
	err error
}

func (e *Encoder) reserve(n int) bool {
	if e.err != nil {
		return false
	}
	if n < 0 || n > MaxPayload-len(e.b) {
		e.err = fmt.Errorf("AGP message exceeds payload limit")
		return false
	}
	return true
}
func (e *Encoder) PutU32(n uint32) {
	if e.reserve(4) {
		e.b = binary.BigEndian.AppendUint32(e.b, n)
	}
}
func (e *Encoder) PutU64(n uint64) {
	if e.reserve(8) {
		e.b = binary.BigEndian.AppendUint64(e.b, n)
	}
}
func (e *Encoder) PutBytes(b []byte) {
	if !e.reserve(4) {
		return
	}
	if len(b) > MaxPayload-len(e.b)-4 {
		e.err = fmt.Errorf("AGP bytes exceed payload limit")
		return
	}
	e.PutU32(uint32(len(b)))
	e.b = append(e.b, b...)
}
func (e *Encoder) PutString(s string) {
	if !e.reserve(4) || len(s) > MaxPayload-len(e.b)-4 {
		if e.err == nil {
			e.err = fmt.Errorf("AGP string exceeds payload limit")
		}
		return
	}
	if !utf8.ValidString(s) {
		e.err = fmt.Errorf("invalid UTF-8")
		return
	}
	e.PutU32(uint32(len(s)))
	e.b = append(e.b, s...)
}
func (e *Encoder) PutBool(b bool) {
	if b {
		e.PutU32(1)
	} else {
		e.PutU32(0)
	}
}
func (e *Encoder) Bytes() ([]byte, error) {
	if e.err != nil {
		return nil, e.err
	}
	return e.b, nil
}

// Decoder consumes a fixed record, with explicit field limits. End must be
// checked before acting on decoded values. No unchecked length allocations.
type Decoder struct {
	b   []byte
	err error
}

func Decode(b []byte) Decoder {
	if len(b) > MaxPayload {
		return Decoder{err: fmt.Errorf("AGP payload too large")}
	}
	return Decoder{b: b}
}
func (d *Decoder) U32() uint32 {
	if d.err != nil {
		return 0
	}
	if len(d.b) < 4 {
		d.err = fmt.Errorf("truncated control field")
		return 0
	}
	n := binary.BigEndian.Uint32(d.b)
	d.b = d.b[4:]
	return n
}
func (d *Decoder) U64() uint64 {
	if d.err != nil {
		return 0
	}
	if len(d.b) < 8 {
		d.err = fmt.Errorf("truncated control field")
		return 0
	}
	n := binary.BigEndian.Uint64(d.b)
	d.b = d.b[8:]
	return n
}
func (d *Decoder) Require(ok bool, message string) {
	if !ok && d.err == nil {
		d.err = fmt.Errorf("%s", message)
	}
}
func (d *Decoder) Count(max uint32) int {
	n := d.U32()
	if n > max {
		d.err = fmt.Errorf("AGP count exceeds limit")
		return 0
	}
	return int(n)
}
func (d *Decoder) Bytes(max uint32) []byte {
	n := d.U32()
	if d.err != nil {
		return nil
	}
	if n > max || uint64(n) > uint64(len(d.b)) {
		d.err = fmt.Errorf("invalid control bytes length")
		return nil
	}
	b := d.b[:n]
	d.b = d.b[n:]
	return b
}
func (d *Decoder) String(max uint32) string {
	n := d.U32()
	if d.err != nil {
		return ""
	}
	if n > max || uint64(n) > uint64(len(d.b)) {
		d.err = fmt.Errorf("invalid control string length")
		return ""
	}
	b := d.b[:n]
	d.b = d.b[n:]
	if !utf8.Valid(b) {
		d.err = fmt.Errorf("invalid UTF-8")
		return ""
	}
	return string(b)
}
func (d *Decoder) Bool() bool {
	n := d.U32()
	if n > 1 && d.err == nil {
		d.err = fmt.Errorf("invalid boolean")
	}
	return n == 1
}
func (d *Decoder) End() error {
	if d.err != nil {
		return d.err
	}
	if len(d.b) != 0 {
		return fmt.Errorf("trailing control bytes")
	}
	return nil
}
