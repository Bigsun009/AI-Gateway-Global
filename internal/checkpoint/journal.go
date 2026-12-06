package checkpoint

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

const MaxRecords = 64
const maxJournalBytes = 64 << 10
const journalName = "recovery.v2.json"
const marker = "AI-Gateway checkpoint v2\nrecovery.v2.json\n"
const migrateDirty = "AI-Gateway checkpoint v2 migration\ndirty\n"
const migrateClean = "AI-Gateway checkpoint v2 migration\nidle\n"
const initializeMarker = "AI-Gateway checkpoint v2 initialization\ndirty\n"

// Record is durable intent/outcome metadata; never contains prompts, paths,
// credentials or caller-provided identifiers. An intent is potentially dispatched.
type Record struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id,omitempty"`
	ParentID  string `json:"parent_id,omitempty"`
	ProjectID string `json:"project_id,omitempty"`
	Route     string `json:"route"`
	Binding   string `json:"binding"`
	Phase     string `json:"phase"`
	Begin     uint64 `json:"begin"`
	End       uint64 `json:"end,omitempty"`
}
type Snapshot struct {
	Version         int      `json:"version"`
	Sequence        uint64   `json:"sequence"`
	SystemUncertain bool     `json:"system_uncertain"`
	Records         []Record `json:"records"`
}

func (s Snapshot) Dirty() bool {
	if s.SystemUncertain {
		return true
	}
	for _, r := range s.Records {
		if r.Phase == "intent" || r.Phase == "uncertain" {
			return true
		}
	}
	return false
}
func initial(dirty bool) Snapshot {
	return Snapshot{Version: 2, SystemUncertain: dirty, Records: []Record{}}
}
func clone(s Snapshot) Snapshot { s.Records = append([]Record{}, s.Records...); return s }
func validID(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 16 && hex.EncodeToString(b) == s
}
func validRoute(r Record) bool {
	if r.Binding == "ticket_bound_agent" || r.Binding == "ticket_bound_callback" {
		if !validID(r.SessionID) || (r.ProjectID != "" && !validID(r.ProjectID)) {
			return false
		}
		if r.Binding == "ticket_bound_agent" {
			return r.Route == "external_agent" && r.ParentID == ""
		}
		return r.Route == "inference_key" && validID(r.ParentID) && r.ParentID != r.ID
	}
	if r.SessionID != "" || r.ParentID != "" || r.ProjectID != "" {
		return false
	}
	switch r.Route {
	case "toolchain_smoke", "model_inspect":
		return r.Binding == "local_operator"
	case "chat", "external_agent":
		return r.Binding == "session_unverified"
	case "inference_key":
		return r.Binding == "standalone_or_legacy_callback_unverified" || r.Binding == "standalone_inference"
	default:
		return false
	}
}
func (s Snapshot) validate() error {
	if s.Version != 2 || s.Records == nil || len(s.Records) > MaxRecords {
		return errors.New("invalid recovery snapshot shape")
	}
	seen := map[string]bool{}
	active := 0
	buildActive := false
	var prev uint64
	for _, r := range s.Records {
		if !validID(r.ID) || !validRoute(r) || seen[r.ID] || r.Begin <= prev || r.Begin > s.Sequence {
			return errors.New("invalid recovery identity or ordering")
		}
		seen[r.ID] = true
		prev = r.Begin
		switch r.Phase {
		case "intent":
			if r.End != 0 {
				return errors.New("invalid pending record")
			}
			active++
			buildActive = buildActive || r.Route == "toolchain_smoke" || r.Route == "model_inspect"
		case "settled", "uncertain", "acknowledged":
			if r.End <= r.Begin || r.End > s.Sequence {
				return errors.New("invalid outcome sequence")
			}
		default:
			return errors.New("invalid recovery phase")
		}
	}
	if active > 2 || (buildActive && active != 1) {
		return errors.New("too many pending intents")
	}
	return nil
}

type envelope struct {
	Payload json.RawMessage `json:"payload"`
	SHA256  string          `json:"sha256"`
}

func encode(s Snapshot) ([]byte, error) {
	if e := s.validate(); e != nil {
		return nil, e
	}
	p, e := json.Marshal(s)
	if e != nil {
		return nil, e
	}
	sum := sha256.Sum256(p)
	return json.Marshal(envelope{p, hex.EncodeToString(sum[:])})
}
func decode(b []byte) (Snapshot, error) {
	var e envelope
	var s Snapshot
	if len(b) > maxJournalBytes || json.Unmarshal(b, &e) != nil {
		return s, errors.New("invalid recovery envelope")
	}
	sum := sha256.Sum256(e.Payload)
	if hex.EncodeToString(sum[:]) != e.SHA256 {
		return s, errors.New("recovery checksum mismatch")
	}
	if err := json.Unmarshal(e.Payload, &s); err != nil {
		return s, err
	}
	canonical, err := encode(s)
	if err != nil {
		return s, err
	}
	if !bytes.Equal(b, canonical) {
		return s, errors.New("noncanonical recovery snapshot")
	}
	return s, nil
}

// Change is emitted only by Core's serialized admission transaction.
// Recover is an operator acknowledgement, never a successful task outcome.
type Change struct {
	SessionID, ParentID, ProjectID string
	Kind                           string
	ID                             string
	Route                          string
	Binding                        string
	Uncertain                      bool
	Dirty                          bool
}

func apply(old Snapshot, c Change) (Snapshot, error) {
	s := clone(old)
	if s.Sequence == math.MaxUint64 {
		return old, errors.New("recovery sequence exhausted")
	}
	s.Sequence++
	switch c.Kind {
	case "begin":
		if s.SystemUncertain {
			return old, errors.New("system recovery required")
		}
		for _, r := range s.Records {
			if r.Phase == "uncertain" {
				return old, errors.New("unresolved outcome requires recovery")
			}
		}
		if c.Binding == "ticket_bound_callback" {
			found := false
			for _, r := range s.Records {
				if r.ID == c.ParentID && r.Binding == "ticket_bound_agent" && r.Phase == "intent" && r.SessionID == c.SessionID && r.ProjectID == c.ProjectID {
					found = true
				}
			}
			if !found {
				return old, errors.New("no matching durable parent")
			}
		}
		for _, r := range s.Records {
			if r.ID == c.ID {
				return old, errors.New("duplicate recovery intent")
			}
		}
		if len(s.Records) == MaxRecords {
			idx := -1
			for i, r := range s.Records {
				if r.Phase == "settled" || r.Phase == "acknowledged" {
					idx = i
					break
				}
			}
			if idx < 0 {
				return old, errors.New("unresolved recovery journal full")
			}
			s.Records = append(s.Records[:idx], s.Records[idx+1:]...)
		}
		s.Records = append(s.Records, Record{ID: c.ID, Route: c.Route, Binding: c.Binding, SessionID: c.SessionID, ParentID: c.ParentID, ProjectID: c.ProjectID, Phase: "intent", Begin: s.Sequence})
	case "settle":
		found := false
		for i := range s.Records {
			r := &s.Records[i]
			if r.ID == c.ID && r.Phase == "intent" {
				r.End = s.Sequence
				r.Phase = "settled"
				if c.Uncertain {
					r.Phase = "uncertain"
				}
				found = true
				break
			}
		}
		if !found {
			return old, errors.New("no matching recovery intent")
		}
	case "recover":
		s.SystemUncertain = false
		for i := range s.Records {
			r := &s.Records[i]
			if r.Phase == "intent" || r.Phase == "uncertain" {
				r.Phase = "acknowledged"
				r.End = s.Sequence
			}
		}
	case "legacy_dirty":
		s.SystemUncertain = true
	default:
		return old, fmt.Errorf("invalid recovery transition %q", c.Kind)
	}
	if s.Dirty() != c.Dirty {
		return old, errors.New("recovery dirty state disagrees with Core")
	}
	if err := s.validate(); err != nil {
		return old, err
	}
	return s, nil
}
