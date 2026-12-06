// Package agp implements the local, single-lane reliable data path. External
// HTTP APIs are not AGP peers. The local staged sink is read back independently
// to verify storage-visible bytes before publication; this is not physical-media
// durability verification or a second full read of the producer.
package agp

import (
	"aigateway/internal/thirdparty/blake3"
	"bytes"
	"context"
	"fmt"
	"hash/crc32"
	"io"
)

const (
	Portion       = 64 << 10
	MinWindow     = 128 << 10
	InitialWindow = 256 << 10
	MaxWindow     = 1 << 20
	MaxRetries    = 2
)

type Sink interface {
	io.ReaderAt
	io.WriterAt
}

type Seal struct {
	Size            int64
	VerifiedThrough int64
	SourceCRC32C    uint32
	SinkCRC32C      uint32
	SourceBLAKE3    [32]byte
	SinkBLAKE3      [32]byte
	Retries         int
	RetryBytes      int64
}

// CopyVerified copies the declared logical range of an immutable source into
// a private staging sink. It does not publish or sync the sink. Only the current
// unverified window is held for replay. Failed windows are narrowed to portions
// only on anomaly. No goroutine, per-portion ACK, or unbounded history.
func CopyVerified(ctx context.Context, src io.ReaderAt, dst Sink, size int64) (Seal, error) {
	seal := Seal{Size: size}
	if size < 0 {
		return seal, fmt.Errorf("invalid transfer length")
	}
	if err := ctx.Err(); err != nil {
		return seal, err
	}
	if size == 0 {
		seal.SourceBLAKE3 = blake3.Sum256(nil)
		seal.SinkBLAKE3 = seal.SourceBLAKE3
		return seal, nil
	}
	sourceHash, sinkHash := blake3.New(32, nil), blake3.New(32, nil)
	buf := make([]byte, int(min(size, MaxWindow)))
	scratch := make([]byte, int(min(size, Portion)))
	window, healthy := InitialWindow, 0
	// read and write exact logical ranges; a short I/O is not a successful commit.
	read := func(r io.ReaderAt, b []byte, off int64) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, e := r.ReadAt(b, off)
		if n != len(b) {
			return io.ErrUnexpectedEOF
		}
		if e != nil && e != io.EOF {
			return e
		}
		return nil
	}
	write := func(b []byte, off int64) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, e := dst.WriteAt(b, off)
		if e != nil {
			return e
		}
		if n != len(b) {
			return io.ErrShortWrite
		}
		return nil
	}
	for off := int64(0); off < size; {
		n := int(min(int64(window), size-off))
		chunk := buf[:n]
		if err := read(src, chunk, off); err != nil {
			return seal, err
		}
		sourceCRC := crc32.Update(seal.SourceCRC32C, table, chunk)
		_, _ = sourceHash.Write(chunk)
		for i := 0; i < n; i += Portion {
			end := min(i+Portion, n)
			if err := write(chunk[i:end], off+int64(i)); err != nil {
				return seal, err
			}
		}
		// Clone committed hash state before each read-back attempt. A failed
		// window must not be added twice to the logical object digest.
		var candidate blake3.Hasher
		verify := func() (uint32, error) {
			candidate = *sinkHash
			sum := seal.SinkCRC32C
			for i := 0; i < n; i += Portion {
				end := min(i+Portion, n)
				r := scratch[:end-i]
				if err := read(dst, r, off+int64(i)); err != nil {
					return 0, err
				}
				sum = crc32.Update(sum, table, r)
				_, _ = candidate.Write(r)
			}
			return sum, nil
		}
		sinkCRC, err := verify()
		if err != nil {
			return seal, err
		}
		recovered := false
		for attempt := 0; sinkCRC != sourceCRC && attempt < MaxRetries; attempt++ {
			recovered = true
			seal.Retries++
			// Exact comparison is reserved for anomaly localization. Reissue only
			// mismatching portions from the retained producer bytes.
			for i := 0; i < n; i += Portion {
				end := min(i+Portion, n)
				r := scratch[:end-i]
				if err := read(dst, r, off+int64(i)); err != nil {
					return seal, err
				}
				if !bytes.Equal(r, chunk[i:end]) {
					if err := write(chunk[i:end], off+int64(i)); err != nil {
						return seal, err
					}
					seal.RetryBytes += int64(end - i)
				}
			}
			sinkCRC, err = verify()
			if err != nil {
				return seal, err
			}
		}
		if sinkCRC != sourceCRC {
			return seal, fmt.Errorf("integrity mismatch at %d..%d", off, off+int64(n))
		}
		*sinkHash = candidate
		seal.SourceCRC32C, seal.SinkCRC32C = sourceCRC, sinkCRC
		off += int64(n)
		seal.VerifiedThrough = off
		if recovered {
			window = max(MinWindow, window/2)
			healthy = 0
		} else {
			healthy++
			if healthy >= 3 {
				window = min(MaxWindow, window*2)
				healthy = 0
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return seal, err
	}
	sourceHash.Sum(seal.SourceBLAKE3[:0])
	sinkHash.Sum(seal.SinkBLAKE3[:0])
	if seal.VerifiedThrough != size || seal.SourceCRC32C != seal.SinkCRC32C || seal.SourceBLAKE3 != seal.SinkBLAKE3 {
		// A CRC collision cannot be accepted as a verified publication.
		seal.VerifiedThrough = 0
		return seal, fmt.Errorf("final verify failed")
	}
	return seal, nil
}
