package adapter

import (
	"net/http"
	"sync"
	"time"
)

// One compact observation per HTTP endpoint; no payloads, unbounded logs or polling.
// Header-level observations do not prove completion integrity or external task state.
type PathSnapshot struct {
	State                string    `json:"state"`
	Observations         uint64    `json:"observations"`
	Failures             uint64    `json:"failures"`
	LastHTTPStatus       int       `json:"last_http_status"`
	HeaderLatencyMS      int64     `json:"header_latency_ms"`
	ValidatedCompletions uint64    `json:"validated_completions"`
	RejectedCompletions  uint64    `json:"rejected_completions"`
	AmbiguousCompletions uint64    `json:"ambiguous_completions"`
	LastCompletion       string    `json:"last_completion,omitempty"`
	LastObserved         time.Time `json:"last_observed"`
}
type pathHealth struct {
	mu        sync.Mutex
	s         PathSnapshot
	good, bad int
}

func (h *pathHealth) observe(d time.Duration, r *http.Response, e error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.s.Observations < ^uint64(0) {
		h.s.Observations++
	}
	h.s.LastObserved = time.Now().UTC()
	h.s.HeaderLatencyMS = d.Milliseconds()
	h.s.LastHTTPStatus = 0
	if r != nil {
		h.s.LastHTTPStatus = r.StatusCode
	}
	// 401/403/429 are application outcomes, not broken TCP; record separately in status.
	if e != nil || r == nil || r.StatusCode >= 500 && r.StatusCode != 501 {
		if h.s.Failures < ^uint64(0) {
			h.s.Failures++
		}
		h.good = 0
		if h.bad < 3 {
			h.bad++
		}
		if h.bad >= 3 {
			h.s.State = "DEGRADED"
		} else if h.s.State != "DEGRADED" {
			h.s.State = "WATCH"
		}
		return
	}
	h.bad = 0
	if h.good < 3 {
		h.good++
	}
	if h.s.State == "DEGRADED" {
		h.s.State = "WATCH"
		h.good = 1
	} else if h.good >= 3 {
		h.s.State = "HEALTHY"
	} else if h.s.State != "HEALTHY" {
		h.s.State = "WATCH"
	}
}
func (c *Client) Health() PathSnapshot {
	c.health.mu.Lock()
	defer c.health.mu.Unlock()
	s := c.health.s
	if s.State == "" {
		s.State = "UNKNOWN"
	}
	return s
}

// ObserveCompletion is separate from header-level path health: a 200 header
// can precede a truncated or malformed stream. "validated" means API-envelope
// validation, not AGP end-to-end verification.
func (c *Client) ObserveCompletion(outcome string) {
	h := &c.health
	h.mu.Lock()
	defer h.mu.Unlock()
	var n *uint64
	switch outcome {
	case "validated":
		n = &h.s.ValidatedCompletions
	case "rejected":
		n = &h.s.RejectedCompletions
	default:
		outcome = "ambiguous"
		n = &h.s.AmbiguousCompletions
	}
	if *n < ^uint64(0) {
		*n++
	}
	h.s.LastCompletion = outcome
}
