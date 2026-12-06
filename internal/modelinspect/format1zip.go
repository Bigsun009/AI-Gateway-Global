// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"math"
)

// Format 1 is deliberately a STORE-only ZIP/ZIP64 container.  A dedicated
// writer keeps one authoritative byte counter so payload alignment and central
// directory offsets cannot disagree.  archive/zip is still used as an
// independent reader/validator after the container is closed.
const (
	format1PayloadAlignment = uint64(65536)
	format1AlignExtraID     = uint16(0x6D4F)
	zip64ExtraIDFormat1     = uint16(0x0001)

	zipLocalHeaderSignature   = uint32(0x04034b50)
	zipCentralHeaderSignature = uint32(0x02014b50)
	zipEOCDSignature          = uint32(0x06054b50)
	zip64EOCDSignature        = uint32(0x06064b50)
	zip64LocatorSignature     = uint32(0x07064b50)
	zipVersion20Format1       = uint16(20)
	zipVersion45Format1       = uint16(45)
	zipUint16Max              = uint64(math.MaxUint16)
	zipUint32Max              = uint64(math.MaxUint32)
	zipFixedTime              = uint16(0)
	zipFixedDate              = uint16(33) // 1980-01-01
)
