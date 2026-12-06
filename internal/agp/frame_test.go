package agp

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"testing"
	"time"
)

func TestFramesRoundtripAndReject(t *testing.T) {
	var b bytes.Buffer
	c := New(&b, &b)
	for i := range 3 {
		if e := c.Write(Frame{Kind: Request, Operation: uint64(i + 1), Payload: []byte("тест")}); e != nil {
			t.Fatal(e)
		}
	}
	for i := range 3 {
		f, e := c.Read()
		if e != nil || f.Kind != Request || f.Operation != uint64(i+1) || string(f.Payload) != "тест" {
			t.Fatal(f, e)
		}
	}
	var wire bytes.Buffer
	if e := New(nil, &wire).Write(Frame{Kind: Request, Operation: 1, Payload: []byte("abc")}); e != nil {
		t.Fatal(e)
	}
	original := bytes.Clone(wire.Bytes())
	for _, name := range []string{"crc", "length", "sequence", "version", "truncated", "legacy"} {
		t.Run(name, func(t *testing.T) {
			p := bytes.Clone(original)
			switch name {
			case "crc":
				p[len(p)-1] ^= 1
			case "length":
				binary.BigEndian.PutUint32(p[24:28], MaxPayload+1)
			case "sequence":
				p[15] = 2
			case "version":
				p[5] = 2
			case "legacy":
				copy(p[:4], "UTL1")
			case "truncated":
				p = p[:len(p)-1]
			}
			r := New(bytes.NewReader(p), nil)
			if _, e := r.Read(); e == nil {
				t.Fatal("bad frame accepted")
			}
			if _, e := r.Read(); e == nil {
				t.Fatal("poisoned direction reused")
			}
		})
	}
	if e := New(nil, io.Discard).Write(Frame{Kind: Request, Payload: make([]byte, MaxPayload+1)}); e == nil {
		t.Fatal("oversize accepted")
	}
}
func TestSessionAuthentication(t *testing.T) {
	l, b, cfg, e := Listen()
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		conn, ch, e := Accept(ctx, l, b, cfg)
		if e == nil {
			defer conn.Close()
			f, err := ch.Read()
			e = err
			if e == nil {
				e = ch.Write(Frame{Kind: Result, Operation: f.Operation, Payload: f.Payload})
			}
		}
		done <- e
	}()
	bad := b
	bad.Pin[0] ^= 1
	if conn, _, e := Dial(ctx, bad); e == nil {
		conn.Close()
		t.Fatal("wrong pin accepted")
	}
	bad = b
	bad.Token[0] ^= 1
	if conn, _, e := Dial(ctx, bad); e == nil {
		conn.Close()
		t.Fatal("wrong token accepted")
	}
	conn, ch, e := Dial(ctx, b)
	if e != nil {
		t.Fatal(e)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	if e = ch.Write(Frame{Kind: Request, Operation: 11, Payload: []byte("test")}); e != nil {
		t.Fatal(e)
	}
	f, e := ch.Read()
	if e != nil || f.Operation != 11 || string(f.Payload) != "test" {
		t.Fatal(f, e)
	}
	if e = <-done; e != nil {
		t.Fatal(e)
	}
}
func TestBootstrapBounds(t *testing.T) {
	b := Bootstrap{Address: "127.0.0.1:1234"}
	b.Pin[3] = 11
	b.Token[7] = 7
	got, e := ReadBootstrap(bytes.NewReader(b.Encode()))
	if e != nil || got != b {
		t.Fatal(got, e)
	}
	b.Address = "0.0.0.0:1234"
	if _, e = ReadBootstrap(bytes.NewReader(b.Encode())); e == nil {
		t.Fatal("nonloopback accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, e = Dial(ctx, b); e == nil {
		t.Fatal("nonloopback dial accepted")
	}
}
