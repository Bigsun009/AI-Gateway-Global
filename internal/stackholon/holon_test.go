package stackholon

import (
	"aigateway/internal/toolpolicy"
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Exercise the real child process and inherited bootstrap, not just net.Pipe.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "--stack-holon" {
		if Run(os.Stdin) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}
func TestChildSmokeRoundtrip(t *testing.T) {
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	root, work := t.TempDir(), t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var definite bool
	r := smokeTracked(ctx, exe, root, work, nil, &definite)
	if !definite {
		t.Fatal("validated preflight rejection was not settled")
	}
	if r.Passed || (!strings.Contains(r.Issue, "requires Windows") && !strings.Contains(r.Issue, "layout incomplete")) {
		t.Fatal(r)
	}
}
func TestRejectMalformedControl(t *testing.T) {
	if _, e := decodeReport([]byte{0, 0, 0, 3}); e == nil {
		t.Fatal("invalid bool accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := smoke(ctx, "", t.TempDir(), t.TempDir(), nil); !strings.Contains(r.Issue, "canceled") {
		t.Fatal(r)
	}
}

func TestCustomPolicyRealChild(t *testing.T) {
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	l := toolpolicy.Limits{CPUPercent: 12, MemoryMiB: 512, Processes: 3}
	var definite bool
	r := smokeTrackedWithLimits(ctx, exe, t.TempDir(), t.TempDir(), l, nil, &definite)
	if !definite || r.Passed || r.RequestedLimits == nil || *r.RequestedLimits != l || len(r.Results) != 0 {
		t.Fatal(r, definite)
	}
}
