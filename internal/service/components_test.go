package service

import (
	"aigateway/internal/components"
	"context"
	"net"
	"path/filepath"
	"strings"
	"testing"
)

func TestComponentOccupiedPortAndInvalidEndpoint(t *testing.T) {
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	target := filepath.Join(t.TempDir(), "Unsloth.exe")
	r, e := OpenComponent(context.Background(), components.Unsloth, target, "http://"+l.Addr().String()+"/v1")
	if e != nil || !strings.Contains(r, "пропущен") {
		t.Fatal(r, e)
	}
	if _, e = OpenComponent(context.Background(), components.Unsloth, target, "http://example.org:8080/v1"); e == nil {
		t.Fatal("remote endpoint accepted")
	}
}
