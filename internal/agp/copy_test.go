package agp

import (
	"aigateway/internal/thirdparty/blake3"
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"io"
	"testing"
)

type sink struct {
	b         []byte
	fault     int
	permanent bool
	writes    int
}

func (s *sink) WriteAt(b []byte, off int64) (int, error) {
	n := copy(s.b[off:], b)
	s.writes++
	if s.fault >= int(off) && s.fault < int(off)+n {
		s.b[s.fault] ^= 1
		if !s.permanent {
			s.fault = -1
		}
	}
	return n, nil
}
func (s *sink) ReadAt(b []byte, off int64) (int, error) { return bytes.NewReader(s.b).ReadAt(b, off) }
func TestLocalVerifiedAndLocalizedRetry(t *testing.T) {
	src := bytes.Repeat([]byte("123456789"), 200000)
	dst := &sink{b: make([]byte, len(src)), fault: Portion + 7}
	v, e := CopyVerified(context.Background(), bytes.NewReader(src), dst, int64(len(src)))
	if e != nil || v.VerifiedThrough != int64(len(src)) || v.Retries != 1 || v.RetryBytes != Portion || !bytes.Equal(src, dst.b) {
		t.Fatal(v, e)
	}
	if v.SourceCRC32C != v.SinkCRC32C || v.SourceBLAKE3 != blake3.Sum256(src) || v.SourceBLAKE3 != v.SinkBLAKE3 {
		t.Fatal(v)
	}
}
func TestLocalFailClosed(t *testing.T) {
	src := bytes.Repeat([]byte{7}, InitialWindow+Portion)
	dst := &sink{b: make([]byte, len(src)), fault: Portion + 7, permanent: true}
	v, e := CopyVerified(context.Background(), bytes.NewReader(src), dst, int64(len(src)))
	if e == nil || v.VerifiedThrough != 0 || v.Retries != MaxRetries {
		t.Fatal(v, e)
	}
	v, e = CopyVerified(context.Background(), bytes.NewReader(src[:10]), dst, 20)
	if !errors.Is(e, io.ErrUnexpectedEOF) || v.VerifiedThrough != 0 {
		t.Fatal(v, e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = CopyVerified(ctx, bytes.NewReader(src), dst, int64(len(src))); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}

// Equal length, different bytes, same CRC32C. Independent final BLAKE3 must
// reject this object even though every CRC window would pass.
type collisionSink struct{ replacement []byte }

func (s collisionSink) WriteAt(b []byte, off int64) (int, error) { return len(b), nil }
func (s collisionSink) ReadAt(b []byte, off int64) (int, error) {
	return bytes.NewReader(s.replacement).ReadAt(b, off)
}
func TestFinalDigestRejectsCRC32CCollision(t *testing.T) {
	a, _ := hex.DecodeString("fda20bdee947e2e7")
	b, _ := hex.DecodeString("4b2055e62da83d05")
	if bytes.Equal(a, b) || crc32.Checksum(a, table) != crc32.Checksum(b, table) {
		t.Fatal("bad collision fixture")
	}
	v, e := CopyVerified(context.Background(), bytes.NewReader(a), collisionSink{b}, int64(len(a)))
	if e == nil || v.VerifiedThrough != 0 || v.SourceCRC32C != v.SinkCRC32C || v.SourceBLAKE3 == v.SinkBLAKE3 {
		t.Fatal(v, e)
	}
}
func TestEmptyObjectSeal(t *testing.T) {
	v, e := CopyVerified(context.Background(), bytes.NewReader(nil), &sink{}, 0)
	if e != nil || v.SourceBLAKE3 != blake3.Sum256(nil) || v.SourceBLAKE3 != v.SinkBLAKE3 {
		t.Fatal(v, e)
	}
}
