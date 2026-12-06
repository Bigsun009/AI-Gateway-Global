package transport

import (
	"aigateway/internal/adapter"
	"aigateway/internal/adapter/canonical"
	"aigateway/internal/config"
	"aigateway/internal/core"
	"aigateway/internal/workspace"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"time"
)

const MaxRequest = 2 << 20

func Handler(c *core.Core, cfg config.Runtime) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", mcpHandler(c, cfg.Listen, ""))
	if key := config.MetadataKey(cfg.UIKey); key != "" {
		mux.HandleFunc("/mcp/metadata", mcpHandler(c, cfg.Listen, key))
	}
	register := func(prefix, key string, infer bool) {
		controlAdmission := make(chan struct{}, 4)
		cancelAdmission := make(chan struct{}, 1)
		dataAdmission := make(chan struct{}, 2)
		probeAdmission := make(chan struct{}, 2)
		telemetryAdmission := make(chan struct{}, 1)
		gpuAdmission := make(chan struct{}, 1)
		auth := func(next http.HandlerFunc) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "no-store")
				if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+key)) != 1 {
					failure(w, 401, "unauthorized")
					return
				}
				if r.URL.RawQuery != "" {
					failure(w, 400, "query not supported")
					return
				}
				admission := controlAdmission
				if r.URL.Path == "/v1/gateway/gpu" {
					admission = gpuAdmission
				} else if r.URL.Path == "/v1/gateway/telemetry" {
					admission = telemetryAdmission
				} else if r.PathValue("task") != "" {
					admission = cancelAdmission
				} else if r.URL.Path == prefix+"/chat/completions" || r.URL.Path == "/v1/responses" || r.URL.Path == "/callback/v1/chat/completions" {
					admission = dataAdmission
				} else if r.URL.Path == "/v1/gateway/inspect" || r.PathValue("id") != "" {
					admission = probeAdmission
				}
				select {
				case admission <- struct{}{}:
					defer func() { <-admission }()
				default:
					w.Header().Set("Retry-After", "1")
					failure(w, 429, "request capacity exhausted; no work admitted")
					return
				}
				next(w, r)
			}
		}
		if !infer {
			mux.HandleFunc("POST /v1/gateway/agent-ticket", auth(func(w http.ResponseWriter, r *http.Request) {
				// No JSON body or caller-chosen identity. Optional pre-existing owner grant.
				b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1))
				token, ok := singleHeader(r, "X-Gateway-Workspace-Grant")
				if err != nil || len(b) != 0 || !ok {
					failure(w, 400, "expected empty body and at most one grant credential")
					return
				}
				ticket, err := c.IssueAgentTicket(token)
				if err != nil {
					switch {
					case errors.Is(err, core.ErrBusy):
						failure(w, 409, "task or ticket already active")
					case errors.Is(err, core.ErrUncertain):
						failure(w, 409, "recover previous execution first")
					case errors.Is(err, core.ErrGrant):
						failure(w, 403, "invalid workspace grant")
					case errors.Is(err, core.ErrModel):
						failure(w, 404, "agent provider disabled")
					default:
						failure(w, 500, "ticket issuance failed")
					}
					return
				}
				jsonOut(w, 201, ticket)
			}))
			mux.HandleFunc("GET /v1/gateway/projects", auth(func(w http.ResponseWriter, r *http.Request) {
				v, err := c.Projects(workspace.Command{Op: workspace.CatalogView})
				if err != nil {
					failure(w, 503, "workspace catalog unavailable")
					return
				}
				type item struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				}
				items := []item{}
				for _, p := range v.Catalog.Projects {
					items = append(items, item{p.ID, p.Name})
				}
				jsonOut(w, 200, map[string]any{"active": v.Catalog.Active, "projects": items, "scope": "local catalog metadata only; no external execution binding"})
			}))
			mux.HandleFunc("GET /v1/gateway/inspect", auth(func(w http.ResponseWriter, r *http.Request) {
				ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
				defer cancel()
				jsonOut(w, 200, c.Inspect(ctx))
			}))
			mux.HandleFunc("GET /v1/gateway/runs/{id}", auth(func(w http.ResponseWriter, r *http.Request) {
				ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
				defer cancel()
				v, err := c.InspectRun(ctx, r.PathValue("id"))
				if err != nil {
					failure(w, 502, "run status unavailable or invalid; execution not confirmed")
					return
				}
				jsonOut(w, 200, v)
			}))
			mux.HandleFunc("GET /v1/gateway/transport", auth(func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 200, c.TransportHealth()) }))
			mux.HandleFunc("GET /v1/gateway/model-routes", auth(func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 200, modelRouteSnapshot(c)) }))
			mux.HandleFunc("GET /v1/gateway/capabilities", auth(func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 200, c.Capabilities()) }))
			mux.HandleFunc("POST /v1/gateway/tasks/{task}/cancel", auth(func(w http.ResponseWriter, r *http.Request) {
				b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1))
				if err != nil || len(b) != 0 {
					failure(w, 400, "expected empty body")
					return
				}
				if !c.RequestCancel(r.PathValue("task")) {
					failure(w, 404, "active task not found")
					return
				}
				jsonOut(w, 202, map[string]string{"status": "cancel_requested", "external_termination": "unconfirmed"})
			}))
			mux.HandleFunc("GET /v1/gateway/gpu", auth(func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 200, c.GPUTelemetry(r.Context())) }))
			mux.HandleFunc("GET /v1/gateway/telemetry", auth(func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 200, c.Telemetry()) }))
			mux.HandleFunc("GET /v1/gateway/resources", auth(func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 200, c.ResourceSnapshot()) }))
			mux.HandleFunc("GET /v1/gateway/tasks", auth(func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 200, c.TaskSnapshot()) }))
			mux.HandleFunc("GET /v1/gateway/status", auth(func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 200, c.Status()) }))
			mux.HandleFunc("GET /v1/gateway/analysis", auth(func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 200, c.LastRequestAnalysis()) }))
			mux.HandleFunc("POST /v1/gateway/recover", auth(func(w http.ResponseWriter, r *http.Request) {
				var ack struct {
					Confirm bool `json:"confirmed_external_idle"`
				}
				d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
				d.DisallowUnknownFields()
				var extra any
				if d.Decode(&ack) != nil || !ack.Confirm || d.Decode(&extra) != io.EOF {
					failure(w, 400, "confirm external execution has stopped")
					return
				}
				if err := c.Recover(); err != nil {
					if errors.Is(err, core.ErrStorage) {
						failure(w, 503, "checkpoint write failed; recovery not confirmed")
					} else {
						failure(w, 409, "active request")
					}
					return
				}
				jsonOut(w, 200, c.Status())
			}))
		}
		mux.HandleFunc("GET "+prefix+"/models", auth(func(w http.ResponseWriter, r *http.Request) {
			type model struct {
				ID          string `json:"id"`
				Object      string `json:"object"`
				OwnedBy     string `json:"owned_by"`
				DisplayName string `json:"display_name,omitempty"`
			}
			data := []model{}
			for _, id := range c.Models(infer) {
				m := model{ID: id, Object: "model", OwnedBy: "gateway"}
				if !infer {
					for _, route := range c.ModelRoutes() {
						if route.Alias == id {
							m.DisplayName = id + " · " + route.TargetModel
							break
						}
					}
				}
				data = append(data, m)
			}
			jsonOut(w, 200, map[string]any{"object": "list", "data": data})
		}))
		handleCompletion := auth(func(w http.ResponseWriter, r *http.Request) {
			mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mt != "application/json" {
				failure(w, 415, "expected application/json")
				return
			}
			b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxRequest))
			if err != nil {
				var max *http.MaxBytesError
				if errors.As(err, &max) {
					failure(w, 413, "request too large")
				} else {
					failure(w, 400, "invalid request body")
				}
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), cfg.Timeout())
			defer cancel()
			start, sok := singleHeader(r, "X-Gateway-Agent-Ticket")
			callback, cok := singleHeader(r, "X-Gateway-Callback-Token")
			rawSeq, qok := singleHeader(r, "X-Gateway-Callback-Sequence")
			if !sok || !cok || !qok {
				failure(w, 400, "duplicate or empty task credential header")
				return
			}
			var sequence uint64
			strictCallback := r.URL.Path == "/callback/v1/chat/completions"
			if strictCallback {
				sequence, err = strconv.ParseUint(rawSeq, 10, 64)
				if start != "" || callback == "" || err != nil || sequence == 0 || strconv.FormatUint(sequence, 10) != rawSeq {
					failure(w, 403, "invalid callback proof")
					return
				}
			} else if callback != "" || rawSeq != "" || (start != "" && (infer || r.URL.Path != "/v1/chat/completions")) {
				failure(w, 403, "task credential not allowed on this route")
				return
			}
			queue, qValid := singleHeader(r, "X-Gateway-Queue")
			if !qValid || (queue != "" && (queue != "1" || infer || start != "" || strictCallback)) {
				failure(w, 400, "queue only supported for direct model requests with X-Gateway-Queue: 1")
				return
			}
			if queue == "1" {
				ctx = core.WithQueuedAdmission(ctx)
			}
			var reply *core.Reply
			var bridge *canonical.ResponseBridge
			if start != "" || strictCallback {
				reply, err = c.ExecuteBound(ctx, infer, b, start, callback, sequence)
			} else if r.URL.Path == "/v1/responses" {
				var normalized canonical.Request
				reply, normalized, err = c.ExecuteResponses(ctx, b)
				if err == nil {
					bridge = canonical.NewResponseBridge(normalized)
				}
			} else {
				reply, err = c.Execute(ctx, infer, b)
			}
			if err != nil {
				switch {
				case errors.Is(err, adapter.ErrNotDispatched):
					failure(w, 503, "upstream unavailable; request was not dispatched")
				case errors.Is(err, core.ErrHostRAM):
					failure(w, 503, "host RAM admission policy denied; request not dispatched")
				case errors.Is(err, core.ErrStorage):
					failure(w, 503, "checkpoint write failed; request not sent")
				case errors.Is(err, core.ErrUncertain):
					failure(w, 409, "upstream state unknown; verify external task and recover")
				case errors.Is(err, core.ErrQueueWait):
					failure(w, 429, "queue full, expired or cancelled; request not dispatched")
				case errors.Is(err, core.ErrBusy):
					failure(w, 429, "busy; verify current task before submitting again")
				case errors.Is(err, core.ErrBinding), errors.Is(err, core.ErrGrant):
					failure(w, 403, "task credential or grant invalid")
				case errors.Is(err, core.ErrModel):
					failure(w, 404, "model not allowed")
				case errors.Is(err, core.ErrCapability):
					failure(w, 422, "provider explicitly reports unsupported capability")
				case errors.Is(err, core.ErrInput):
					failure(w, 400, err.Error())
				case errors.Is(err, context.Canceled):
					failure(w, 409, "local request cancelled; check task and recovery state")
				case errors.Is(err, context.DeadlineExceeded), errors.Is(ctx.Err(), context.DeadlineExceeded):
					failure(w, 504, "upstream timeout; execution state unknown")
				default:
					failure(w, 502, "upstream unavailable; execution state unknown")
				}
				return
			}
			defer reply.Close()
			res := reply.Response
			if res.StatusCode < 200 || res.StatusCode >= 300 {
				slog.Warn("upstream rejected", "status", res.StatusCode, "inference", infer)
				code := 502
				switch res.StatusCode {
				case 400, 401, 403, 404, 405, 415, 422, 429:
					reply.Reject() // explicit rejection, no retry
					if reply.Commit() != nil {
						failure(w, 503, "checkpoint settlement failed; verify external task")
						return
					}
				}
				if res.StatusCode == 429 {
					code = 429
				}
				failure(w, code, "upstream rejected request; inspect upstream logs before retry")
				return
			}
			mt, _, err = mime.ParseMediaType(res.Header.Get("Content-Type"))
			if err != nil {
				failure(w, 502, "unexpected upstream content type")
				return
			}
			if (reply.Stream && mt != "text/event-stream") || (!reply.Stream && mt != "application/json") {
				failure(w, 502, "upstream response mode mismatch")
				return
			}
			// Per-request selected destination, encoded as base64url UTF-8 JSON.
			// A configured target is not a verified runtime identity.
			if raw, e := json.Marshal(reply.Route); e == nil {
				w.Header().Set("X-Gateway-Route", base64.RawURLEncoding.EncodeToString(raw))
			}
			switch mt {
			case "application/json":
				b, err := io.ReadAll(io.LimitReader(res.Body, adapter.MaxResponse+1))
				if err != nil || len(b) > adapter.MaxResponse || adapter.ValidateCompletion(b) != nil {
					failure(w, 502, "invalid or incomplete upstream response; check task state")
					return
				}
				if bridge != nil {
					b, err = bridge.Convert(b)
					if err != nil {
						failure(w, 502, "unsupported or invalid upstream response; check task state")
						return
					}
				}
				reply.Complete()
				if reply.Commit() != nil {
					failure(w, 503, "checkpoint settlement failed; result not published")
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(200)
				_, _ = w.Write(b)
			case "text/event-stream":
				// Only publish complete validated events; missing DONE aborts the connection.
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("X-Accel-Buffering", "no")
				rc := http.NewResponseController(w)
				started := false
				commit := func() error { reply.Complete(); return reply.Commit() }
				relay := func(r io.Reader, emit func([]byte) error) error {
					return adapter.RelayCommittedSSE(r, emit, reply.Agent, commit)
				}
				if bridge != nil {
					relay = func(r io.Reader, emit func([]byte) error) error { return bridge.StreamCommitted(r, emit, commit) }
				}
				err = relay(res.Body, func(event []byte) error {
					if !started {
						w.WriteHeader(200)
						started = true
					}
					if _, e := w.Write(event); e != nil {
						return e
					}
					return rc.Flush()
				})
				if err != nil {
					slog.Warn("stream not confirmed complete")
					if !started {
						if errors.Is(err, core.ErrStorage) {
							failure(w, 503, "checkpoint settlement failed; result not published")
							return
						}
						failure(w, 502, "invalid or incomplete upstream stream")
						return
					}
					panic(http.ErrAbortHandler)
				}
			default:
				failure(w, 502, "unexpected upstream content type")
			}
		})
		mux.HandleFunc("POST "+prefix+"/chat/completions", handleCompletion)
		if !infer {
			mux.HandleFunc("POST /v1/responses", handleCompletion)
		} else {
			mux.HandleFunc("POST /callback/v1/chat/completions", handleCompletion)
		}
	}
	register("/v1", cfg.UIKey, false)
	register("/inference/v1", cfg.InferenceKey, true)
	return mux
}
func failure(w http.ResponseWriter, code int, msg string) {
	jsonOut(w, code, map[string]any{"error": map[string]any{"message": msg, "type": "gateway_error"}})
}
func jsonOut(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}

// No silent fallback when a supplied credential header is empty or ambiguous.
func singleHeader(r *http.Request, name string) (string, bool) {
	v := r.Header.Values(name)
	if len(v) == 0 {
		return "", true
	}
	if len(v) != 1 || v[0] == "" {
		return "", false
	}
	return v[0], true
}
