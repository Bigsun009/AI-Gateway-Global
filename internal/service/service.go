// Package service owns the single Core, listener and checkpoint for one running gateway.
package service

import (
	"aigateway/internal/checkpoint"
	"aigateway/internal/config"
	"aigateway/internal/core"
	"aigateway/internal/core/subengine/telemetry"
	"aigateway/internal/core/subengine/telemetry/gpu"
	"aigateway/internal/transport"
	"aigateway/internal/workspace"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

type Server struct {
	Core     *core.Core
	MCPURL   string
	listener net.Listener
	http     *http.Server
	store    *checkpoint.Store
	mu       sync.Mutex
	closed   bool
	handlers sync.WaitGroup
	conns    map[net.Conn]http.ConnState
	once     sync.Once
}

func Open(configPath string, cfg config.Runtime) (*Server, error) {
	return OpenWithObservation(configPath, cfg, nil, nil)
}
func OpenWithObservation(configPath string, cfg config.Runtime, host *telemetry.Sampler, graphics *gpu.Sampler) (*Server, error) {
	if (cfg.ModelEnabled() && (cfg.Unsloth.Model == config.UnslothMarker || slices.Contains(cfg.InferenceModels, config.UnslothMarker) || slices.Contains(cfg.InferenceModels, config.HermesMarker))) || (cfg.AgentEnabled() && cfg.Hermes.Model == config.HermesMarker) {
		return nil, fmt.Errorf("configuration contains unresolved model IDs; use prepare or select models manually")
	}
	p, err := filepath.Abs(configPath)
	if err != nil {
		return nil, err
	}
	p, err = filepath.EvalSymlinks(p)
	if err != nil {
		return nil, err
	}
	l, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return nil, err
	}
	store, dirty, err := checkpoint.Open(filepath.Join(filepath.Dir(p), "gateway-state"))
	if err != nil {
		l.Close()
		return nil, fmt.Errorf("checkpoint: %w", err)
	}
	w, workspaceErr := workspace.Open(filepath.Join(filepath.Dir(p), "gateway-state"), filepath.Dir(p))
	s := &Server{Core: core.NewPersistentWithObservation(cfg, store, dirty, host, graphics), MCPURL: "http://" + cfg.Listen + "/mcp", listener: newBoundedListener(l, 32), store: store, conns: make(map[net.Conn]http.ConnState, 32)}
	s.Core.AttachWorkspace(w, workspaceErr)
	next := transport.Handler(s.Core, cfg)
	s.http = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			http.Error(w, "gateway stopping", http.StatusServiceUnavailable)
			return
		}
		s.handlers.Add(1)
		s.mu.Unlock()
		defer s.handlers.Done()
		next.ServeHTTP(w, r)
	}), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: cfg.Timeout() + 40*time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32 << 10, ConnState: s.trackConn}
	return s, nil
}

// Run holds the ownership lock until all admitted handlers release their state.
// A forced HTTP close is not proof of external task cancellation.
func (s *Server) Run(ctx context.Context) error {
	var result error
	ran := false
	s.once.Do(func() {
		ran = true
		defer s.store.Close()
		defer s.listener.Close()
		done := make(chan error, 1)
		go func() { done <- s.http.Serve(s.listener) }()
		select {
		case result = <-done:
			if errors.Is(result, http.ErrServerClosed) {
				result = nil
			}
			s.block()
			_ = s.http.Close()
		case <-ctx.Done():
			s.block()
			shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err := s.http.Shutdown(shutdown)
			cancel()
			if err != nil {
				_ = s.http.Close()
				result = fmt.Errorf("active connections interrupted; upstream execution state unknown")
			}
			<-done
		}
		s.handlers.Wait()
		s.Core.CloseWorkspaceGrants()
	})
	if !ran {
		return os.ErrInvalid
	}
	return result
}

// Track at most the bounded listener's capacity. On shutdown, idle and new
// sockets have no admitted work and must not consume the active-work grace.
func (s *Server) trackConn(c net.Conn, state http.ConnState) {
	s.mu.Lock()
	switch state {
	case http.StateClosed, http.StateHijacked:
		delete(s.conns, c)
	default:
		s.conns[c] = state
	}
	closeNow := s.closed && (state == http.StateNew || state == http.StateIdle)
	s.mu.Unlock()
	if closeNow {
		_ = c.Close()
	}
}
func (s *Server) block() {
	s.mu.Lock()
	s.closed = true
	var idle []net.Conn
	for c, state := range s.conns {
		if state == http.StateNew || state == http.StateIdle {
			idle = append(idle, c)
		}
	}
	s.mu.Unlock()
	// Any racing handler still must pass the closed gate; no admitted handler
	// is closed by this list because StateActive precedes admission.
	for _, c := range idle {
		_ = c.Close()
	}
}
