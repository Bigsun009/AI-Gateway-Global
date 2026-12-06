package modelinspect

import (
	"context"
	"errors"
	"io"
	"math"
)

// Limits apply to each GGUF parse, including ZIP/STORE sections. They are
// structural parser limits, not a process-wide heap budget or model size limit.
const (
	ggufReadBudget    uint64 = 128 << 20
	ggufMaxMetadata   uint64 = 65536
	ggufMaxTensors    uint64 = 262144
	ggufMaxArrayItems uint64 = 2000000
	ggufMaxEOG        uint64 = 4096
)

var ErrGGUFLimit = errors.New("GGUF parser structural or byte budget exceeded")

type boundedGGUFReader struct {
	ctx       context.Context
	reader    io.ReadSeeker
	size, pos int64
	remaining uint64
}

func (r *boundedGGUFReader) allowRead(n uint64) error {
	if e := r.ctx.Err(); e != nil {
		return e
	}
	if n > r.remaining {
		return ErrGGUFLimit
	}
	if n > uint64(r.size-r.pos) {
		return io.ErrUnexpectedEOF
	}
	return nil
}
func (r *boundedGGUFReader) Read(p []byte) (int, error) {
	if e := r.allowRead(uint64(len(p))); e != nil {
		return 0, e
	}
	n, e := r.reader.Read(p)
	r.pos += int64(n)
	r.remaining -= uint64(n)
	if ce := r.ctx.Err(); ce != nil {
		return n, ce
	}
	return n, e
}
func (r *boundedGGUFReader) Seek(offset int64, whence int) (int64, error) {
	if e := r.ctx.Err(); e != nil {
		return r.pos, e
	}
	var base int64
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		base = r.pos
	case io.SeekEnd:
		base = r.size
	default:
		return r.pos, errors.New("invalid GGUF seek")
	}
	if offset < -base || offset > math.MaxInt64-base {
		return r.pos, io.ErrUnexpectedEOF
	}
	next := base + offset
	if next > r.size {
		return r.pos, io.ErrUnexpectedEOF
	}
	actual, e := r.reader.Seek(next, io.SeekStart)
	if e != nil {
		return r.pos, e
	}
	if actual != next {
		return r.pos, errors.New("unexpected GGUF seek position")
	}
	r.pos = actual
	return actual, r.ctx.Err()
}
