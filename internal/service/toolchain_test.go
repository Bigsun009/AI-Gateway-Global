package service

import (
	"aigateway/internal/checkpoint"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSmokeRespectsCheckpoint(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "gateway.cfg")
	if e := os.WriteFile(p, []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	r := Smoke(context.Background(), p, "", nil)
	if r.Passed || !strings.Contains(r.Issue, "Допуск не подтверждён") {
		t.Fatal(r)
	}
	s, _, e := checkpoint.Open(filepath.Join(dir, "gateway-state"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if e = s.Save(false); e != nil {
		t.Fatal(e)
	}
	r = Smoke(context.Background(), p, "", nil)
	if r.Passed || !strings.Contains(r.Issue, "Остановите локальный API") {
		t.Fatal(r)
	}
}

func TestToolCompletionWithheldUntilCommit(t *testing.T) {
	var seen []int
	observe, publish := holdToolCompletion(func(n, total int, name string) { seen = append(seen, n) })
	observe(0, 19, "verify")
	observe(18, 19, "run")
	observe(19, 19, "done")
	if len(seen) != 2 {
		t.Fatal("premature completion", seen)
	}
	publish()
	publish()
	if len(seen) != 3 || seen[2] != 19 {
		t.Fatal(seen)
	}
}
