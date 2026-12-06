package core

import (
	"aigateway/internal/config"
	"errors"
	"testing"
)

type memoryStore struct {
	dirty  bool
	fail   bool
	writes int
}

func (s *memoryStore) Save(dirty bool) error {
	s.writes++
	if s.fail {
		return errors.New("test write failure")
	}
	s.dirty = dirty
	return nil
}

func TestDurableAdmission(t *testing.T) {
	s := &memoryStore{dirty: true}
	c := NewPersistent(config.Runtime{}, s, true)
	if _, err := c.admit(false, true); !errors.Is(err, ErrUncertain) {
		t.Fatal(err)
	}
	if err := c.Recover(); err != nil || s.dirty {
		t.Fatal(err, s.dirty)
	}
	finish, err := c.admit(false, true)
	if err != nil || !s.dirty {
		t.Fatal(err, s.dirty)
	}
	callback, err := c.admit(true, false)
	if err != nil {
		t.Fatal(err)
	}
	callback("")
	if !s.dirty {
		t.Fatal("parent still active")
	}
	finish("")
	if s.dirty || c.Status().Uncertain {
		t.Fatal(c.Status())
	}
}
func TestCheckpointFailureFailsClosed(t *testing.T) {
	s := &memoryStore{fail: true}
	c := NewPersistent(config.Runtime{}, s, false)
	if _, err := c.admit(false, true); !errors.Is(err, ErrStorage) {
		t.Fatal(err)
	}
	if st := c.Status(); !st.Uncertain || !st.StorageFault || st.UIActive {
		t.Fatal(st)
	}
	if err := c.Recover(); !errors.Is(err, ErrStorage) {
		t.Fatal(err)
	}
	s.fail = false
	if err := c.Recover(); err != nil {
		t.Fatal(err)
	}
	finish, err := c.admit(false, true)
	if err != nil || !s.dirty {
		t.Fatal(err)
	}
	s.fail = true
	finish("")
	if st := c.Status(); !st.Uncertain || !st.StorageFault || st.UIActive || !s.dirty {
		t.Fatal(st)
	}
}
func TestUIRejectedWhileStandaloneInferenceActive(t *testing.T) {
	c := New(config.Runtime{})
	done, err := c.admit(true, false)
	if err != nil {
		t.Fatal(err)
	}
	defer done("")
	if _, err := c.admit(false, true); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
}
