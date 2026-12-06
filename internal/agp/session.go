package agp

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"math/big"
	"net"
	"time"
)

// Bootstrap is delivered only through the inherited private stdin pipe. It
// carries a per-launch bearer secret and pinned ephemeral server certificate.
// TLS uses standard cryptography; CRC32C is an independent corruption check.
type Bootstrap struct {
	Address    string
	Pin, Token [32]byte
}

func (b Bootstrap) Encode() []byte {
	v := append([]byte{byte(len(b.Address))}, []byte(b.Address)...)
	v = append(v, b.Pin[:]...)
	return append(v, b.Token[:]...)
}
func ReadBootstrap(r io.Reader) (Bootstrap, error) {
	var b Bootstrap
	var n [1]byte
	if _, e := io.ReadFull(r, n[:]); e != nil {
		return b, e
	}
	if n[0] == 0 || n[0] > 64 {
		return b, fmt.Errorf("invalid bootstrap length")
	}
	p := make([]byte, int(n[0])+64)
	if _, e := io.ReadFull(r, p); e != nil {
		return b, e
	}
	b.Address = string(p[:n[0]])
	copy(b.Pin[:], p[n[0]:int(n[0])+32])
	copy(b.Token[:], p[int(n[0])+32:])
	host, _, e := net.SplitHostPort(b.Address)
	if e != nil || host != "127.0.0.1" {
		return b, fmt.Errorf("non-loopback AGP endpoint")
	}
	return b, nil
}
func Listen() (net.Listener, Bootstrap, *tls.Config, error) {
	var b Bootstrap
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		return nil, b, nil, e
	}
	now := time.Now()
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, e := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if e != nil {
		return nil, b, nil, e
	}
	b.Pin = sha256.Sum256(der)
	if _, e = rand.Read(b.Token[:]); e != nil {
		return nil, b, nil, e
	}
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return nil, b, nil, e
	}
	b.Address = l.Addr().String()
	return l, b, &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}, nil
}
func Accept(ctx context.Context, l net.Listener, b Bootstrap, cfg *tls.Config) (net.Conn, *Channel, error) {
	// One expected child, bounded handshake attempts. Caller owns the listener.
	deadline := time.Now().Add(10 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	tcp, ok := l.(*net.TCPListener)
	if !ok {
		return nil, nil, fmt.Errorf("invalid listener")
	}
	_ = tcp.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = l.Close() })
	defer stop()
	for range 4 {
		raw, e := l.Accept()
		if e != nil {
			return nil, nil, e
		}
		conn := tls.Server(raw, cfg)
		_ = conn.SetDeadline(minTime(deadline, time.Now().Add(3*time.Second)))
		ch := New(conn, conn)
		f, e := ch.Read()
		if e == nil && f.Kind == Hello && f.Operation == 0 && subtle.ConstantTimeCompare(f.Payload, b.Token[:]) == 1 {
			e = ch.Write(Frame{Kind: Ready})
			if e == nil {
				_ = conn.SetDeadline(time.Time{})
				return conn, ch, nil
			}
		}
		_ = conn.Close()
	}
	return nil, nil, fmt.Errorf("AGP handshake rejected")
}
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
func Dial(ctx context.Context, b Bootstrap) (net.Conn, *Channel, error) {
	host, _, err := net.SplitHostPort(b.Address)
	if err != nil || host != "127.0.0.1" {
		return nil, nil, fmt.Errorf("non-loopback AGP endpoint")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, InsecureSkipVerify: true, VerifyConnection: func(s tls.ConnectionState) error {
		if len(s.PeerCertificates) != 1 {
			return fmt.Errorf("unexpected peer certificate")
		}
		h := sha256.Sum256(s.PeerCertificates[0].Raw)
		if subtle.ConstantTimeCompare(h[:], b.Pin[:]) != 1 {
			return fmt.Errorf("AGP certificate pin mismatch")
		}
		return nil
	}}
	conn, e := (&tls.Dialer{Config: cfg}).DialContext(ctx, "tcp4", b.Address)
	if e != nil {
		return nil, nil, e
	}
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	ch := New(conn, conn)
	if e = ch.Write(Frame{Kind: Hello, Payload: b.Token[:]}); e == nil {
		var f Frame
		f, e = ch.Read()
		if e == nil && (f.Kind != Ready || f.Operation != 0 || len(f.Payload) != 0) {
			e = fmt.Errorf("invalid AGP readiness")
		}
	}
	if e == nil {
		e = ctx.Err()
	}
	if e != nil {
		_ = conn.Close()
		return nil, nil, e
	}
	if !stop() {
		_ = conn.Close()
		return nil, nil, context.Canceled
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, ch, nil
}
