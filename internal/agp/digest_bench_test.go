package agp

import (
	"aigateway/internal/thirdparty/blake3"
	"crypto/sha256"
	"fmt"
	"hash/crc32"
	"testing"
)

var digestResult [32]byte
var crcResult uint32

func BenchmarkDigest(b *testing.B) {
	for _, size := range []int{64 << 10, 1 << 20, 16 << 20} {
		p := make([]byte, size)
		for i := range p {
			p[i] = byte(i % 251)
		}
		b.Run(fmt.Sprintf("CRC32C/%d", size), func(b *testing.B) {
			b.SetBytes(int64(size))
			b.ReportAllocs()
			for b.Loop() {
				crcResult = crc32.Checksum(p, table)
			}
		})
		b.Run(fmt.Sprintf("SHA256/%d", size), func(b *testing.B) {
			b.SetBytes(int64(size))
			b.ReportAllocs()
			for b.Loop() {
				digestResult = sha256.Sum256(p)
			}
		})
		b.Run(fmt.Sprintf("BLAKE3/%d", size), func(b *testing.B) {
			b.SetBytes(int64(size))
			b.ReportAllocs()
			for b.Loop() {
				digestResult = blake3.Sum256(p)
			}
		})
	}
}
