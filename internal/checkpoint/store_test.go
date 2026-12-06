package checkpoint

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreLifecycle(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	s, dirty, err := Open(dir)
	if err != nil || !dirty {
		t.Fatalf("first open: %t %v", dirty, err)
	}
	defer s.Close()
	if _, err = os.Stat(filepath.Join(dir, "admission.v1.backup")); !os.IsNotExist(err) {
		t.Fatalf("a new v2 store has no v1 backup: %v", err)
	}
	if second, _, e := Open(dir); e == nil {
		second.Close()
		t.Fatal("second owner admitted")
	}
	if err = s.Save(false); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, dirty, err = Open(dir)
	if err != nil || dirty {
		t.Fatalf("clean reopen: %t %v", dirty, err)
	}
	if err = s.Save(true); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, dirty, err = Open(dir)
	if err != nil || !dirty {
		t.Fatalf("dirty reopen: %t %v", dirty, err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if err = s.Save(false); err == nil {
		t.Fatal("closed store accepted write")
	}
}

func TestInterruptedInitializationResumesWithoutMigration(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "admission.state")
	if err := os.WriteFile(p, []byte(initializeMarker), 0600); err != nil {
		t.Fatal(err)
	}
	s, dirty, err := Open(dir)
	if err != nil || !dirty {
		t.Fatalf("resume initialization: %t %v", dirty, err)
	}
	defer s.Close()
	b, err := os.ReadFile(p)
	if err != nil || string(b) != marker {
		t.Fatalf("unexpected marker %q: %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "admission.v1.backup")); !os.IsNotExist(err) {
		t.Fatalf("a resumed v2 store has no v1 backup: %v", err)
	}
}

func TestCorruptCheckpointPreserved(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "admission.state")
	raw := []byte("unknown version or corrupt state")
	if err := os.WriteFile(p, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if s, _, err := Open(dir); err == nil {
		s.Close()
		t.Fatal("accepted corrupt checkpoint")
	}
	b, err := os.ReadFile(p)
	if err != nil || string(b) != string(raw) {
		t.Fatalf("corrupt checkpoint changed: %q %v", b, err)
	}
}
