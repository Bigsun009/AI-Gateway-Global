package stackholon

import (
	"aigateway/internal/agp"
	"aigateway/internal/toolchain"
)

func encodeReport(r toolchain.SmokeReport) ([]byte, error) {
	var e agp.Encoder
	toolchain.PutSmokeReport(&e, r)
	return e.Bytes()
}
func decodeReport(b []byte) (toolchain.SmokeReport, error) {
	d := agp.Decode(b)
	r := toolchain.GetSmokeReport(&d)
	return r, d.End()
}
