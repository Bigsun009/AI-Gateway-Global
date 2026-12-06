// Package agp implements bounded, authenticated native exchange. TCP is only a
// byte channel; the wire framing and operation semantics belong to this package.
package agp

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"sync"
)

const MaxPayload = 1 << 20
const headerSize = 32
const Version uint16 = 1
const (
	Hello uint16 = iota + 1
	Ready
	Request
	Progress
	Result
	Cancel
)

var table = crc32.MakeTable(crc32.Castagnoli)

type Frame struct {
	Kind      uint16
	Operation uint64
	Payload   []byte
}

// Exactly one reader and one serialized writer per session. A framing error
// poisons the direction; callers must close, not search for another magic word.
type Channel struct {
	r                 io.Reader
	w                 io.Writer
	send, recv        uint64
	mu                sync.Mutex
	readBad, writeBad bool
}

func New(r io.Reader, w io.Writer) *Channel { return &Channel{r: r, w: w} }
func validKind(k uint16) bool               { return k >= Hello && k <= Cancel }
func (c *Channel) Write(f Frame) (err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.writeBad {
		return fmt.Errorf("AGP write direction closed")
	}
	if !validKind(f.Kind) || len(f.Payload) > MaxPayload || c.send == ^uint64(0) {
		return fmt.Errorf("invalid AGP frame")
	}
	defer func() {
		if err != nil {
			c.writeBad = true
		}
	}()
	var h [headerSize]byte
	copy(h[:4], "AGP1")
	binary.BigEndian.PutUint16(h[4:6], Version)
	binary.BigEndian.PutUint16(h[6:8], f.Kind)
	binary.BigEndian.PutUint64(h[8:16], c.send+1)
	binary.BigEndian.PutUint64(h[16:24], f.Operation)
	binary.BigEndian.PutUint32(h[24:28], uint32(len(f.Payload)))
	binary.BigEndian.PutUint32(h[28:32], crc32.Update(crc32.Checksum(h[:28], table), table, f.Payload))
	if err = writeAll(c.w, h[:]); err != nil {
		return err
	}
	if err = writeAll(c.w, f.Payload); err != nil {
		return err
	}
	c.send++
	return nil
}
func writeAll(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, e := w.Write(b)
		if e != nil {
			return e
		}
		if n <= 0 || n > len(b) {
			return io.ErrShortWrite
		}
		b = b[n:]
	}
	return nil
}
func (c *Channel) Read() (f Frame, err error) {
	if c.readBad {
		return f, fmt.Errorf("AGP read direction closed")
	}
	defer func() {
		if err != nil {
			c.readBad = true
		}
	}()
	var h [headerSize]byte
	if _, err = io.ReadFull(c.r, h[:]); err != nil {
		return f, err
	}
	k := binary.BigEndian.Uint16(h[6:8])
	seq := binary.BigEndian.Uint64(h[8:16])
	n := binary.BigEndian.Uint32(h[24:28])
	if string(h[:4]) != "AGP1" || binary.BigEndian.Uint16(h[4:6]) != Version || !validKind(k) || c.recv == ^uint64(0) || seq != c.recv+1 || n > MaxPayload {
		return f, fmt.Errorf("invalid AGP header")
	}
	b := make([]byte, int(n))
	if _, err = io.ReadFull(c.r, b); err != nil {
		return f, err
	}
	if crc32.Update(crc32.Checksum(h[:28], table), table, b) != binary.BigEndian.Uint32(h[28:32]) {
		return f, fmt.Errorf("AGP CRC32C mismatch")
	}
	c.recv++
	return Frame{k, binary.BigEndian.Uint64(h[16:24]), b}, nil
}
