// Package devtools serves the Clicky UI debug console protocol.
// Mount only behind developer access controls. Captures are shared by
// everyone with access to this console.
package devtools

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/flanksource/clicky/api"
	"github.com/flanksource/clicky/cache/registry"
	"github.com/flanksource/clicky/entity"
	"github.com/flanksource/clicky/rpc"
	rpchttp "github.com/flanksource/clicky/rpc/http"
	"github.com/google/uuid"
)

const root = "/api/v1/devtools"
const capacity = 200

type Console struct {
	registry *registry.Registry
	lifetime context.Context
	stop     context.CancelFunc
	mu       sync.Mutex
	records  []summary
	sequence uint64
	changed  chan struct{}
}

type summary struct {
	ServerTiming string            `json:"serverTiming"`
	ID           string            `json:"id"`
	Sequence     uint64            `json:"sequence"`
	Source       map[string]string `json:"source"`
	StartedAt    time.Time         `json:"startedAt"`
	Duration     float64           `json:"durationMs"`
	Rows         int               `json:"rows"`
	Status       int               `json:"status"`
	Level        string            `json:"level"`
	Operations   []operation       `json:"operations"`
	Counts       map[string]int    `json:"counts"`
}
type operation struct {
	Index    int     `json:"index"`
	Provider string  `json:"provider"`
	Query    string  `json:"query"`
	Duration float64 `json:"durationMs"`
	Rows     int     `json:"rows"`
	Error    string  `json:"error,omitempty"`
	Admin    bool    `json:"admin"`
	ReadOnly *bool   `json:"readOnly,omitempty"`
}

type capture struct {
	sync.Mutex
	registry *registry.Registry
	ops      []operation
}

// New observes only requests armed through this console's Middleware.
// A nil registry selects registry.Default. Call Close on server shutdown.
func New(reg *registry.Registry) *Console {
	if reg == nil {
		reg = registry.Default
	}
	ctx, stop := context.WithCancel(context.Background())
	return &Console{registry: reg, changed: make(chan struct{}), lifetime: ctx, stop: stop}
}

// Close releases connected event streams before HTTP server shutdown.
func (c *Console) Close() { c.stop() }

func (rec *capture) observe(_ context.Context, e entity.OperationEvent) {
	rec.Lock()
	defer rec.Unlock()
	op := operation{Index: len(rec.ops) + 1, Provider: e.Entity, Query: e.Entity + "." + e.Verb, Duration: milliseconds(e.Duration), Admin: e.Admin, ReadOnly: e.ReadOnly}
	if e.Entity == "cache" {
		if resource, ok := rec.registry.Resource(e.TargetID); ok {
			op.Query = "cache." + resource.Name + "." + e.Verb
		}
	}
	if e.Error != nil {
		op.Error = "operation failed"
	} else if e.Result != nil {
		result := e.Result
		if paged, ok := result.(api.Paged); ok {
			result = paged.PageRows()
		}
		v := reflect.ValueOf(result)
		switch v.Kind() {
		case reflect.Invalid:
			case reflect.Slice, reflect.Array:
			op.Rows = v.Len()
		default:
			op.Rows = 1
		}
	}
	rec.ops = append(rec.ops, op)
}

func milliseconds(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// RegisterRoutes mounts the console on the host mux so the SSE hub can
// resolve its stream subscriptions.
func (c *Console) RegisterRoutes(mux *http.ServeMux) {
	api := c.routes()
	mux.HandleFunc(root+"/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		stop := context.AfterFunc(c.lifetime, cancel)
		defer stop()
		api.ServeHTTP(w, r.WithContext(rpc.ContextWithRequest(ctx, r)))
	})
}

// Middleware captures requests bearing X-Debug-Level.
// Only operation metadata is retained. Paths, parameters and bodies may
// contain credentials and are never copied into the buffer.
func (c *Console) Middleware(next http.Handler) http.Handler {
	timed := rpchttp.TimingMiddleware(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == root || strings.HasPrefix(r.URL.Path, root+"/") {
			next.ServeHTTP(w, r)
			return
		}
		level := r.Header.Get("X-Debug-Level")
		switch level {
		case "", "off":
			next.ServeHTTP(w, r)
			return
		case "debug", "trace", "trace1", "trace2", "trace3", "trace4":
		default:
			http.Error(w, "invalid X-Debug-Level", http.StatusBadRequest)
			return
		}
		rec := &capture{registry: c.registry}
		s := summary{ID: uuid.NewString(), StartedAt: time.Now(), Level: level, Source: map[string]string{"surface": "entity", "method": r.Method}}
		w.Header().Set("X-Debug-Id", s.ID)
		writer := &statusWriter{ResponseWriter: w}
		ctx := entity.ContextWithOperationListener(r.Context(), rec.observe)
		timings, installed := rpchttp.TimingsFromContext(ctx)
		if installed {
			next.ServeHTTP(writer, r.WithContext(ctx))
		} else {
			timed.ServeHTTP(writer, r.WithContext(ctx))
		}
		elapsed := time.Since(s.StartedAt)
		s.Duration = milliseconds(elapsed)
		s.ServerTiming = strings.Join(w.Header().Values("Server-Timing"), ", ")
		// An outer middleware stamps bodyless responses after we return.
		if s.ServerTiming == "" && installed {
			s.ServerTiming = timings.ServerTiming(elapsed)
		}
		s.Status = writer.status
		if s.Status == 0 {
			s.Status = http.StatusOK
		}
		rec.Lock()
		s.Operations = slices.Clone(rec.ops)
		rec.Unlock()
		if len(s.Operations) == 0 {
			return
		}
		s.Source["profile"] = s.Operations[0].Query
		last := &s.Operations[len(s.Operations)-1]
		// Raw registry routes write directly to HTTP and return no entity result.
		if last.Provider == "cache" && s.Status < 300 && r.Method == http.MethodGet {
			var start, end int
			if _, err := fmt.Sscanf(w.Header().Get("Content-Range"), "%d-%d/", &start, &end); err == nil && end >= start {
				last.Rows = end - start + 1
			} else if strings.HasSuffix(last.Query, ".get") && s.Status == http.StatusOK {
				last.Rows = 1
			}
		}
		s.Rows = last.Rows
		s.Counts = map[string]int{"operations": len(s.Operations), "harEntries": 0, "harDropped": 0, "logLines": 0, "logDropped": 0, "probes": 0, "inspections": 0}
		c.publish(s)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 && code >= 200 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}
func (w *statusWriter) Flush() { _ = http.NewResponseController(w.ResponseWriter).Flush() }

func (c *Console) publish(s summary) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sequence++
	s.Sequence = c.sequence
	if len(c.records) == capacity {
		c.records = slices.Delete(c.records, 0, 1)
	}
	c.records = append(c.records, s)
	close(c.changed)
	c.changed = make(chan struct{})
}
