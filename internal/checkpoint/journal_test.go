package checkpoint

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func begin(i int) Change {
	return Change{Kind: "begin", ID: fmt.Sprintf("%032x", i), Route: "chat", Binding: "session_unverified", Dirty: true}
}
func TestMigrationAndJournalCrash(t *testing.T) {
	for _, legacy := range []string{cleanRecord, dirtyRecord, migrateClean, migrateDirty} {
		t.Run(fmt.Sprintf("%q", legacy), func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "admission.state")
			if e := os.WriteFile(p, []byte(legacy), 0600); e != nil {
				t.Fatal(e)
			}
			dirty := legacy == dirtyRecord || legacy == migrateDirty
			if legacy == migrateDirty || legacy == migrateClean {
				v := cleanRecord
				if dirty {
					v = dirtyRecord
				}
				if e := os.WriteFile(filepath.Join(dir, "admission.v1.backup"), []byte(v), 0600); e != nil {
					t.Fatal(e)
				}
			}
			s, d, e := Open(dir)
			if e != nil || d != dirty {
				t.Fatal(d, e)
			}
			raw, _ := os.ReadFile(p)
			if string(raw) != marker {
				t.Fatal(string(raw))
			}
			backup, _ := os.ReadFile(filepath.Join(dir, "admission.v1.backup"))
			if (string(backup) == dirtyRecord) != dirty {
				t.Fatal(string(backup))
			}
			if e = s.Apply(Change{Kind: "recover"}); e != nil {
				t.Fatal(e)
			}
			if e = s.Apply(begin(1)); e != nil {
				t.Fatal(e)
			}
			s.Close()
			s, d, e = Open(dir)
			if e != nil || !d {
				t.Fatal(d, e)
			}
			defer s.Close()
			v := s.Snapshot()
			if len(v.Records) != 1 || v.Records[0].Phase != "intent" || v.Records[0].ID != begin(1).ID {
				t.Fatal(v)
			}
			if e = s.Apply(Change{Kind: "recover"}); e != nil {
				t.Fatal(e)
			}
			if v = s.Snapshot(); v.Dirty() || v.Records[0].Phase != "acknowledged" {
				t.Fatal(v)
			}
		})
	}
}
func TestJournalBoundedAndPreservesUncertain(t *testing.T) {
	s := initial(false)
	var e error
	s, e = apply(s, begin(1))
	if e != nil {
		t.Fatal(e)
	}
	for i := 2; i < 100; i++ {
		s, e = apply(s, begin(i))
		if e != nil {
			t.Fatal(e)
		}
		s, e = apply(s, Change{Kind: "settle", ID: begin(i).ID, Dirty: true})
		if e != nil {
			t.Fatal(e)
		}
	}
	if len(s.Records) != MaxRecords || s.Records[0].ID != begin(1).ID || s.Records[0].Phase != "intent" {
		t.Fatal(s)
	}
	if _, e = apply(s, begin(100)); e != nil {
		t.Fatal(e)
	}
	if _, e = apply(s, Change{Kind: "settle", ID: begin(101).ID, Dirty: true}); e == nil {
		t.Fatal("unknown intent")
	}
	if _, e = apply(s, Change{Kind: "settle", ID: begin(1).ID, Dirty: false, Uncertain: true}); e == nil {
		t.Fatal("dirty mismatch")
	}
	s, e = apply(s, Change{Kind: "settle", ID: begin(1).ID, Dirty: true, Uncertain: true})
	if e != nil {
		t.Fatal(e)
	}
	if !s.Dirty() {
		t.Fatal("uncertain lost")
	}
}
func TestJournalCorruptionAndMissingNeverRecreated(t *testing.T) {
	for _, missing := range []bool{false, true} {
		t.Run(fmt.Sprint(missing), func(t *testing.T) {
			dir := t.TempDir()
			s, _, e := Open(dir)
			if e != nil {
				t.Fatal(e)
			}
			s.Close()
			p := filepath.Join(dir, journalName)
			if missing {
				e = os.Remove(p)
			} else {
				e = os.WriteFile(p, []byte(`{"payload":{},"sha256":"bad"}`), 0600)
			}
			if e != nil {
				t.Fatal(e)
			}
			if s, _, e = Open(dir); e == nil {
				s.Close()
				t.Fatal("corruption accepted")
			}
			if missing {
				if _, e = os.Stat(p); !os.IsNotExist(e) {
					t.Fatal(e)
				}
			} else {
				b, _ := os.ReadFile(p)
				if string(b) != `{"payload":{},"sha256":"bad"}` {
					t.Fatal(string(b))
				}
			}
		})
	}
}
func TestWriteFaultRecoveryAndSnapshotIsolation(t *testing.T) {
	dir := t.TempDir()
	s, _, e := Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if e = s.Apply(Change{Kind: "recover"}); e != nil {
		t.Fatal(e)
	}
	if e = s.Apply(begin(1)); e != nil {
		t.Fatal(e)
	}
	v := s.Snapshot()
	v.Records[0].ID = "forged"
	if s.Snapshot().Records[0].ID != begin(1).ID {
		t.Fatal("mutable")
	}
	// Nonempty directory at the fixed temporary path blocks atomic write.
	tmp := filepath.Join(dir, journalName+".tmp")
	if e = os.Mkdir(tmp, 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(tmp, "block"), []byte("x"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = s.Apply(Change{Kind: "settle", ID: begin(1).ID}); e == nil {
		t.Fatal("write should fail")
	}
	if !s.Snapshot().Dirty() {
		t.Fatal("intent erased")
	}
	if e = os.RemoveAll(tmp); e != nil {
		t.Fatal(e)
	}
	if e = s.Apply(begin(2)); e == nil {
		t.Fatal("work after fault")
	}
	if e = s.Apply(Change{Kind: "recover"}); e != nil {
		t.Fatal(e)
	}
	if v = s.Snapshot(); v.Dirty() || v.Records[0].Phase != "acknowledged" {
		t.Fatal(v)
	}
}
func TestMigrationInterruptedAfterJournal(t *testing.T) {
	dir := t.TempDir()
	for name, value := range map[string]string{"admission.state": migrateDirty, "admission.v1.backup": dirtyRecord} {
		if e := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); e != nil {
			t.Fatal(e)
		}
	}
	b, e := encode(initial(true))
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, journalName), b, 0600); e != nil {
		t.Fatal(e)
	}
	s, d, e := Open(dir)
	if e != nil || !d {
		t.Fatal(d, e)
	}
	s.Close()
}

func TestPristineRollbackAndCrashResume(t *testing.T) {
	for _, interrupted := range []bool{false, true} {
		t.Run(fmt.Sprint(interrupted), func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "admission.state")
			if e := os.WriteFile(p, []byte(cleanRecord), 0600); e != nil {
				t.Fatal(e)
			}
			s, d, e := Open(dir)
			if e != nil || d {
				t.Fatal(d, e)
			}
			if e = RollbackV1(dir); e == nil {
				t.Fatal("rollback while owned")
			}
			s.Close()
			if interrupted {
				if e = os.WriteFile(p, []byte(rollbackMarker), 0600); e != nil {
					t.Fatal(e)
				}
				if e = os.Remove(filepath.Join(dir, journalName)); e != nil {
					t.Fatal(e)
				}
				if s, _, e = Open(dir); e == nil {
					s.Close()
					t.Fatal("startup during rollback")
				}
			}
			if e = RollbackV1(dir); e != nil {
				t.Fatal(e)
			}
			b, _ := os.ReadFile(p)
			if string(b) != cleanRecord {
				t.Fatal(string(b))
			}
			if _, e = os.Stat(filepath.Join(dir, journalName)); !os.IsNotExist(e) {
				t.Fatal(e)
			}
			if e = RollbackV1(dir); e != nil {
				t.Fatal("idempotent rollback", e)
			}
		})
	}
}
func TestRollbackRefusesActivityAndDirtyMigration(t *testing.T) {
	for _, old := range []string{cleanRecord, dirtyRecord} {
		t.Run(fmt.Sprintf("%q", old), func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "admission.state")
			if e := os.WriteFile(p, []byte(old), 0600); e != nil {
				t.Fatal(e)
			}
			s, _, e := Open(dir)
			if e != nil {
				t.Fatal(e)
			}
			if old == cleanRecord {
				if e = s.Apply(begin(1)); e != nil {
					t.Fatal(e)
				}
				if e = s.Apply(Change{Kind: "settle", ID: begin(1).ID}); e != nil {
					t.Fatal(e)
				}
			}
			s.Close()
			if e = RollbackV1(dir); e == nil {
				t.Fatal("unsafe rollback")
			}
			b, _ := os.ReadFile(p)
			if string(b) != marker {
				t.Fatal("marker changed")
			}
		})
	}
}

func TestToolIntentExclusive(t *testing.T) {
	s := initial(false)
	c := Change{Kind: "begin", ID: fmt.Sprintf("%032x", 1), Route: "toolchain_smoke", Binding: "local_operator", Dirty: true}
	next, e := apply(s, c)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = apply(next, begin(2)); e == nil {
		t.Fatal("parallel tool and inference intent")
	}
	c.ID = fmt.Sprintf("%032x", 2)
	if _, e = apply(next, c); e == nil {
		t.Fatal("parallel tools")
	}
}
