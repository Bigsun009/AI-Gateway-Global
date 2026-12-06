package desktopctl

import (
	"aigateway/internal/agp"
	"aigateway/internal/modelregistry"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestProbeRuntimeVersionWire(t *testing.T) {
	left, right := net.Pipe()
	defer left.Close()
	defer right.Close()
	client := NewClient(left, agp.New(left, left))
	id, sha := strings.Repeat("a", 32), strings.Repeat("b", 64)
	done := make(chan error, 1)
	go func() {
		defer right.Close()
		wire := agp.New(right, right)
		f, err := wire.Read()
		if err != nil {
			done <- err
			return
		}
		d := agp.Decode(f.Payload)
		if d.U32() != opProbeLocalRuntimeVersion || d.String(32) != id || d.String(64) != sha || !d.Bool() || d.End() != nil {
			done <- fmt.Errorf("invalid version probe request")
			return
		}
		var progress agp.Encoder
		progress.PutU32(50)
		progress.PutU32(100)
		progress.PutString("runtime_initial")
		payload, _ := progress.Bytes()
		if err = wire.Write(agp.Frame{Kind: agp.Progress, Operation: f.Operation, Payload: payload}); err != nil {
			done <- err
			return
		}
		var report, result agp.Encoder
		if err = modelEncode(&report, modelregistry.VersionEvidence{Revision: modelregistry.VersionProbeRevision, Status: "version_unrecognized"}); err != nil {
			done <- err
			return
		}
		raw, _ := report.Bytes()
		result.PutString("")
		result.PutBytes(raw)
		payload, _ = result.Bytes()
		done <- wire.Write(agp.Frame{Kind: agp.Result, Operation: f.Operation, Payload: payload})
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	progressOK := false
	v, err := client.ProbeLocalRuntimeVersion(ctx, id, sha, true, func(n, total int, phase string) { progressOK = n == 50 && total == 100 && phase == "runtime_initial" })
	if err != nil || !progressOK || v.Status != "version_unrecognized" {
		t.Fatal(v, err, progressOK)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
}
