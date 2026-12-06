package checkpoint

import (
	"aigateway/internal/durable"
	"errors"
	"os"
	"path/filepath"
)

const rollbackMarker = "AI-Gateway checkpoint v2 rollback\npristine idle\n"

// RollbackV1 is an explicit offline operation, never called during startup.
// Only a clean migration with NO subsequent durable transition is reversible.
// The reservation marker blocks both versions during the destructive step.
// The only removed file is the verified, empty v2 journal.
func RollbackV1(dir string) error {
	s, e := lockStore(dir)
	if e != nil {
		return e
	}
	defer s.Close()
	raw, e := readBounded(filepath.Join(s.dir, "admission.state"), 128)
	if e != nil {
		return e
	}
	backup, e := readBounded(filepath.Join(s.dir, "admission.v1.backup"), 128)
	if e != nil || string(backup) != cleanRecord {
		return errors.New("rollback requires original idle v1 backup")
	}
	v, e := s.readJournal()
	if string(raw) == cleanRecord && errors.Is(e, os.ErrNotExist) {
		return nil
	} // already completed
	if string(raw) != marker && string(raw) != rollbackMarker {
		return errors.New("rollback requires committed v2 or interrupted rollback")
	}
	if e == nil {
		if v.Sequence != 0 || v.Dirty() || len(v.Records) != 0 {
			return errors.New("rollback forbidden after v2 activity or uncertain state")
		}
	} else if !(string(raw) == rollbackMarker && errors.Is(e, os.ErrNotExist)) {
		return e
	}
	if string(raw) == marker {
		if e = s.replace("admission.state", []byte(rollbackMarker)); e != nil {
			return e
		}
	}
	if e = os.Remove(filepath.Join(s.dir, journalName)); e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	// Reuse directory durability barrier before making v1 accessible.
	if e = durable.SyncDir(s.dir); e != nil {
		return e
	}
	return s.replace("admission.state", backup)
}
