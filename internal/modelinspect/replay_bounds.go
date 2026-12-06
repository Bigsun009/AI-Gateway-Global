package modelinspect

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	maxPackageEntries     = 1025 // 1024 payloads + manifest
	maxPackageDirectory   = 16 << 20
	maxReplayMetadataRead = 256 << 20
)

var ErrInspectionLimit = errors.New("inspection structural or metadata budget exceeded")

// replayReader checks cancellation on every read. A sticky error prevents
// optional semantic probes from swallowing cancellation or budget exhaustion.
// A snapshot of the validated ZIP suffix prevents archive/zip from allocating
// based on a concurrently changed central-directory count. The actual file is
// still independently hashed twice. This is not a hostile-writer sandbox.
type replayReader struct {
	ctx            context.Context
	src            io.ReaderAt
	suffix         []byte
	start          int64
	limited        bool
	remaining      int64
	failure        error
	verifySnapshot bool
	report         func(int64)
}

func (r *replayReader) ReadAt(p []byte, off int64) (int, error) {
	if r.failure != nil {
		return 0, r.failure
	}
	if e := r.ctx.Err(); e != nil {
		r.failure = e
		return 0, e
	}
	if r.limited && int64(len(p)) > r.remaining {
		r.failure = ErrInspectionLimit
		return 0, r.failure
	}
	if off < 0 {
		return 0, fmt.Errorf("negative offset")
	}
	n := 0
	var e error
	if r.verifySnapshot {
		n, e = r.src.ReadAt(p, off)
		if n > 0 && off+int64(n) > r.start {
			first := max(off, r.start)
			last := off + int64(n)
			if last-r.start > int64(len(r.suffix)) || !bytes.Equal(p[first-off:n], r.suffix[first-r.start:last-r.start]) {
				r.failure = errors.New("ZIP metadata changed during container hashing")
				return 0, r.failure
			}
		}
	} else {
		if len(r.suffix) > 0 && off < r.start && int64(len(p)) > r.start-off {
			k := int(r.start - off)
			n, e = r.src.ReadAt(p[:k], off)
			if e != nil {
				return n, e
			}
			off += int64(n)
		}
		if len(r.suffix) > 0 && off >= r.start {
			at := off - r.start
			if at < int64(len(r.suffix)) {
				n += copy(p[n:], r.suffix[at:])
			}
			if n < len(p) {
				e = io.EOF
			}
		} else {
			n, e = r.src.ReadAt(p, off)
		}
	}
	if r.limited {
		r.remaining -= int64(n)
	}
	if n > 0 && r.report != nil {
		r.report(int64(n))
	}
	if ce := r.ctx.Err(); ce != nil {
		r.failure = ce
		return n, ce
	}
	return n, e
}
func (r *replayReader) check() error {
	if r.failure != nil {
		return r.failure
	}
	return r.ctx.Err()
}

// Strict single-disk ZIP/ZIP64 format 1 preflight, before archive/zip can
// allocate its file table. No central-directory rebasing, trailing data or
// alternate directory interpretation is accepted. Central-directory records are counted
// from actual bytes, not just the untrusted end record.
func packageZIP(ctx context.Context, src io.ReaderAt, size int64) (*zip.Reader, *replayReader, int64, error) {
	r := &replayReader{ctx: ctx, src: src}
	invalid := func() (*zip.Reader, *replayReader, int64, error) {
		return nil, nil, 0, fmt.Errorf("invalid .omodel ZIP directory")
	}
	if size < 22 {
		return invalid()
	}
	tailLen := min(size, int64(65557))
	tail := make([]byte, tailLen)
	if _, e := r.ReadAt(tail, size-tailLen); e != nil {
		return nil, nil, 0, e
	}
	// Match archive/zip's last signature choice; reject ambiguous/trailing bytes.
	pos := -1
	for i := len(tail) - 22; i >= 0; i-- {
		if binary.LittleEndian.Uint32(tail[i:]) == zipEOCDSignature {
			pos = i
			break
		}
	}
	if pos < 0 {
		return invalid()
	}
	b := tail[pos:]
	u16 := binary.LittleEndian.Uint16
	u32 := binary.LittleEndian.Uint32
	u64 := binary.LittleEndian.Uint64
	if len(b) != 22+int(u16(b[20:])) || u16(b[4:]) != 0 || u16(b[6:]) != 0 || u16(b[8:]) != u16(b[10:]) {
		return invalid()
	}
	count, ds, do := uint64(u16(b[10:])), uint64(u32(b[12:])), uint64(u32(b[16:]))
	end := size - tailLen + int64(pos)
	if count == zipUint16Max || ds == zipUint32Max || do == zipUint32Max {
		if end < 20+56 {
			return invalid()
		}
		loc := make([]byte, 20)
		if _, e := r.ReadAt(loc, end-20); e != nil {
			return nil, nil, 0, e
		}
		if u32(loc) != zip64LocatorSignature || u32(loc[4:]) != 0 || u32(loc[16:]) != 1 {
			return invalid()
		}
		off := u64(loc[8:])
		if off != uint64(end-20-56) {
			return invalid()
		}
		z := make([]byte, 56)
		if _, e := r.ReadAt(z, int64(off)); e != nil {
			return nil, nil, 0, e
		}
		if u32(z) != zip64EOCDSignature || u64(z[4:]) != 44 || u32(z[16:]) != 0 || u32(z[20:]) != 0 || u64(z[24:]) != u64(z[32:]) {
			return invalid()
		}
		count, ds, do = u64(z[32:]), u64(z[40:]), u64(z[48:])
		end = int64(off)
	}
	if count > maxPackageEntries || ds > maxPackageDirectory {
		return nil, nil, 0, ErrInspectionLimit
	}
	if count == 0 || ds < 46*count || do > uint64(end) || ds != uint64(end)-do {
		return invalid()
	}
	// Snapshot the directory + end records, and also the search window used by
	// archive/zip. This bounds all allocations before handing control to it.
	start := min(int64(do), size-tailLen)
	suffix := make([]byte, size-start)
	if _, e := r.ReadAt(suffix, start); e != nil {
		return nil, nil, 0, e
	}
	if !bytes.Equal(suffix[size-tailLen-start:], tail) {
		return invalid()
	}
	// Recheck ZIP64 end records in snapshot against the parsed values.
	if end != size-tailLen+int64(pos) {
		z := suffix[end-start:]
		if len(z) < 76 || u32(z) != zip64EOCDSignature || u64(z[4:]) != 44 || u32(z[16:]) != 0 || u32(z[20:]) != 0 || u64(z[24:]) != count || u64(z[32:]) != count || u64(z[40:]) != ds || u64(z[48:]) != do || u32(z[56:]) != zip64LocatorSignature || u32(z[60:]) != 0 || u64(z[64:]) != uint64(end) || u32(z[72:]) != 1 {
			return invalid()
		}
	}
	dir := suffix[int64(do)-start : end-start]
	for i := uint64(0); i < count; i++ {
		if e := ctx.Err(); e != nil {
			return nil, nil, 0, e
		}
		if len(dir) < 46 || u32(dir) != zipCentralHeaderSignature || u16(dir[34:]) != 0 {
			return invalid()
		}
		n := 46 + int(u16(dir[28:])) + int(u16(dir[30:])) + int(u16(dir[32:]))
		if n > len(dir) {
			return invalid()
		}
		dir = dir[n:]
	}
	if len(dir) != 0 {
		return invalid()
	}
	r.suffix = suffix
	r.start = start
	r.limited = true
	r.remaining = maxReplayMetadataRead
	zr, e := zip.NewReader(r, size)
	if e != nil {
		return nil, nil, 0, e
	}
	if len(zr.File) != int(count) {
		return invalid()
	}
	return zr, r, int64(do), nil
}
