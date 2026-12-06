// Package checkpoint persists admission safety and bounded operation metadata.
package checkpoint

import (
	"aigateway/internal/durable"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

const dirtyRecord = "AI-Gateway checkpoint v1\ndirty\n"
const cleanRecord = "AI-Gateway checkpoint v1\nidle\n"

type Store struct {
	mu        sync.Mutex
	dir       string
	lock      *os.File
	published atomic.Pointer[Snapshot]
	fault     bool
}

// Open holds the OS ownership lock. Migration reserves the directory with a
// marker old binaries reject BEFORE any v2 dispatch. An interrupted migration
// can only resume from its recorded original state, never infer a clean state.
func Open(dir string) (*Store, bool, error) {
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, false, err
	}
	s, err := lockStore(dir)
	if err != nil {
		return nil, false, err
	}
	v, err := s.open()
	if err != nil {
		s.Close()
		return nil, false, err
	}
	s.published.Store(&v)
	return s, v.Dirty(), nil
}
func lockStore(dir string) (*Store, error) {
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	if err = durable.SyncDir(filepath.Dir(dir)); err != nil {
		return nil, err
	}
	l, err := os.OpenFile(filepath.Join(dir, "owner.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = lockExclusive(l); err != nil {
		l.Close()
		return nil, fmt.Errorf("checkpoint directory unavailable or already owned: %w", err)
	}
	return &Store{dir: dir, lock: l}, nil

}

// View holds an existing owner lock during a read-only operation. No state,
// lock file or migration is created when inspecting an unused installation.
func View(dir string, read func(dirty bool) error) error {
	real, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, os.ErrNotExist) {
		return read(true)
	}
	if err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(real, "owner.lock"), os.O_RDWR, 0)
	if err == nil {
		defer lock.Close()
		if err = lockExclusive(lock); err != nil {
			return fmt.Errorf("checkpoint directory unavailable or already owned: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	s := Store{dir: real}
	b, err := readBounded(filepath.Join(real, "admission.state"), 128)
	if errors.Is(err, os.ErrNotExist) {
		if err = s.checkInitialArtifacts(); err != nil {
			return err
		}
		return read(true)
	}
	if err != nil {
		return err
	}
	switch string(b) {
	case marker:
		v, err := s.readJournal()
		if err != nil {
			return err
		}
		return read(v.Dirty())
	case cleanRecord, dirtyRecord:
		if _, err := os.Lstat(filepath.Join(real, journalName)); !errors.Is(err, os.ErrNotExist) {
			return errors.New("unexpected v2 journal with v1 marker")
		}
		return read(string(b) == dirtyRecord)
	case initializeMarker, migrateDirty, migrateClean, rollbackMarker:
		return read(true)
	default:
		return errors.New("invalid checkpoint; preserve file and inspect external tasks")
	}
}
func readBounded(path string, max int64) ([]byte, error) {
	st, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !st.Mode().IsRegular() || st.Size() > max {
		return nil, errors.New("invalid checkpoint file")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, max+1))
	if e == nil && int64(len(b)) > max {
		e = errors.New("checkpoint too large")
	}
	return b, e
}
func (s *Store) readJournal() (Snapshot, error) {
	b, e := readBounded(filepath.Join(s.dir, journalName), maxJournalBytes)
	if e != nil {
		return Snapshot{}, e
	}
	return decode(b)
}
func (s *Store) open() (Snapshot, error) {
	p := filepath.Join(s.dir, "admission.state")
	b, e := readBounded(p, 128)
	if errors.Is(e, os.ErrNotExist) {
		if e = s.checkInitialArtifacts(); e != nil {
			return Snapshot{}, e
		}
		// A new v2 installation has no original v1 file to back up.
		b = []byte(initializeMarker)
		if e = s.replace("admission.state", b); e != nil {
			return Snapshot{}, e
		}
	} else if e != nil {
		return Snapshot{}, e
	}
	switch string(b) {
	case marker:
		return s.readJournal()
	case initializeMarker:
		if _, err := os.Lstat(filepath.Join(s.dir, "admission.v1.backup")); !errors.Is(err, os.ErrNotExist) {
			return Snapshot{}, errors.New("unexpected v1 backup during v2 initialization")
		}
		return s.finishInitial(initial(true))
	case cleanRecord, dirtyRecord:
		// A v2 journal cannot exist before the migration reservation.
		if _, x := os.Lstat(filepath.Join(s.dir, journalName)); !errors.Is(x, os.ErrNotExist) {
			return Snapshot{}, errors.New("unexpected v2 journal with v1 marker")
		}
		// A backup may exist after a crash before reserving migration. It is not
		// authoritative: re-read v1 and refresh backup under the exclusive lock.
		if e = s.replace("admission.v1.backup", b); e != nil {
			return Snapshot{}, e
		}
		m := migrateDirty
		if string(b) == cleanRecord {
			m = migrateClean
		}
		if e = s.replace("admission.state", []byte(m)); e != nil {
			return Snapshot{}, e
		}
		b = []byte(m)
	case migrateDirty, migrateClean:
	default:
		return Snapshot{}, errors.New("invalid checkpoint; preserve file and inspect external tasks")
	}
	expected := dirtyRecord
	if string(b) == migrateClean {
		expected = cleanRecord
	}
	backup, e := readBounded(filepath.Join(s.dir, "admission.v1.backup"), 128)
	if e != nil || string(backup) != expected {
		return Snapshot{}, errors.New("migration backup missing or inconsistent")
	}
	return s.finishInitial(initial(expected == dirtyRecord))
}

func (s *Store) checkInitialArtifacts() error {
	for _, name := range []string{journalName, "admission.v1.backup"} {
		if _, err := os.Lstat(filepath.Join(s.dir, name)); !errors.Is(err, os.ErrNotExist) {
			return errors.New("checkpoint marker missing; preserve state")
		}
	}
	return nil
}

func (s *Store) finishInitial(v Snapshot) (Snapshot, error) {
	if existing, x := s.readJournal(); x == nil {
		if existing.Sequence != 0 || len(existing.Records) != 0 || existing.SystemUncertain != v.SystemUncertain {
			return Snapshot{}, errors.New("unexpected initial journal")
		}
	} else if errors.Is(x, os.ErrNotExist) {
		if e := s.writeJournal(v); e != nil {
			return Snapshot{}, e
		}
	} else {
		return Snapshot{}, x
	}
	if e := s.replace("admission.state", []byte(marker)); e != nil {
		return Snapshot{}, e
	}
	return v, nil
}
func (s *Store) replace(name string, b []byte) error {
	tmp := filepath.Join(s.dir, name+".tmp")
	if e := os.Remove(tmp); e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	f, e := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer os.Remove(tmp)
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	if e = durable.ReplaceFile(tmp, filepath.Join(s.dir, name)); e != nil {
		return e
	}
	return durable.SyncDir(s.dir)
}
func (s *Store) writeJournal(v Snapshot) error {
	b, e := encode(v)
	if e != nil {
		return e
	}
	return s.replace(journalName, b)
}

// Snapshot returns the last confirmed durable state without waiting for disk I/O.
func (s *Store) Snapshot() Snapshot {
	if v := s.published.Load(); v != nil {
		return clone(*v)
	}
	return Snapshot{}
}
func (s *Store) Apply(c Change) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lock == nil {
		return errors.New("checkpoint store closed")
	}
	old := s.Snapshot()
	if s.fault {
		if c.Kind != "recover" {
			return errors.New("checkpoint fault requires recovery")
		}
		// A failed replace/barrier can have committed. Re-read before acknowledgement.
		var e error
		old, e = s.readJournal()
		if e != nil {
			return e
		}
	}
	v, e := apply(old, c)
	if e != nil {
		return e
	}
	if e = s.writeJournal(v); e != nil {
		s.fault = true
		return e
	}
	s.published.Store(&v)
	s.fault = false
	return nil
}

// Save is the legacy explicit dirty/ack API used by existing local maintenance
// and tests; production admission emits typed changes instead.
func (s *Store) Save(dirty bool) error {
	kind := "recover"
	if dirty {
		kind = "legacy_dirty"
	}
	return s.Apply(Change{Kind: kind, Dirty: dirty})
}
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lock == nil {
		return nil
	}
	e := s.lock.Close()
	s.lock = nil
	return e
}
