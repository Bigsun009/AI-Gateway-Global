package agp

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func TestSnapshotIdentityAndIntegrity(t *testing.T) {
	s := NewText("abc", "input/данные #1.txt", "123456789")
	if s.Ref.CRC32C != 0xe3069283 || s.Ref.Size != 9 || !s.Ref.Verify([]byte(s.Text)) {
		t.Fatal(s.Ref)
	}
	if !strings.HasPrefix(s.Ref.URI, "workspace://abc/input/") || strings.Contains(s.Ref.URI, " #") {
		t.Fatal(s.Ref.URI)
	}
	if s.Ref.Verify([]byte("123456780")) || s.Ref.Verify([]byte("1234567890")) {
		t.Fatal("changed bytes accepted")
	}
	next := NewText("abc", "input/данные #1.txt", "123456780")
	if next.Ref.URI != s.Ref.URI || next.Ref.Generation == s.Ref.Generation {
		t.Fatal("logical identity or generation")
	}
}

func TestLegacyObjectRejected(t *testing.T) {
	s := NewText("abc", "data.txt", "hello")
	if s.Ref.Version != 2 || !s.Ref.Verify([]byte(s.Text)) {
		t.Fatal(s.Ref)
	}
	old := s.Ref
	old.Version = 1
	old.Generation = fmt.Sprintf("%x", sha256.Sum256([]byte(s.Text)))
	if old.Verify([]byte(s.Text)) {
		t.Fatal("legacy algorithm accepted as BLAKE3")
	}
}
