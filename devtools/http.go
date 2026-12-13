package devtools

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strconv"
	"time"

	"github.com/flanksource/clicky/entity"
	"github.com/flanksource/clicky/sse"
)

func (c *Console) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+root+"/events", func(w http.ResponseWriter, _ *http.Request) {
		names := []string{}
		for _, res := range c.registry.DebugSnapshot().Resources() {
			if res.Changes {
				names = append(names, res.Name)
			}
		}
		respond(w, names)
	})
	mux.HandleFunc("GET "+root+"/events/{resource}", func(w http.ResponseWriter, r *http.Request) {
		c.registry.DebugSnapshot().ServeChanges(w, r)
	})
	mux.HandleFunc("GET "+root+"/cache", func(w http.ResponseWriter, r *http.Request) {
		rows, err := c.registry.DebugSnapshot().Inspect(r.Context())
		if err != nil {
			if errors.Is(err, fs.ErrPermission) {
				http.Error(w, "cache inspection forbidden", http.StatusForbidden)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		respond(w, rows)
	})
	mux.HandleFunc("GET "+root+"/records", c.read)
	mux.HandleFunc("GET "+root+"/stream", c.read)
	mux.HandleFunc("GET "+root+"/records/{id}", func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		for _, s := range c.records {
			if s.ID == r.PathValue("id") {
				c.mu.Unlock()
				operations := make([]map[string]any, 0, len(s.Operations))
				for _, op := range s.Operations {
					operations = append(operations, map[string]any{
						"provider": op.Provider, "error": op.Error,
						"request":  map[string]any{"method": s.Source["method"], "query": op.Query, "options": op},
						"response": map[string]int{"status": s.Status},
					})
				}
				respond(w, map[string]any{"summary": s, "operations": operations})
				return
			}
		}
		c.mu.Unlock()
		http.NotFound(w, r)
	})
	mux.HandleFunc("DELETE "+root+"/records", func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.records = nil
		c.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

func respond(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (c *Console) since(after uint64) ([]summary, <-chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []summary{}
	for _, s := range c.records {
		if s.Sequence > after {
			out = append(out, s)
		}
	}
	return out, c.changed
}

func (c *Console) read(w http.ResponseWriter, r *http.Request) {
	raw := r.Header.Get("Last-Event-ID")
	if raw == "" {
		raw = r.URL.Query().Get("after")
	}
	var after uint64
	if raw != "" {
		n, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			http.Error(w, "invalid capture sequence", http.StatusBadRequest)
			return
		}
		after = n
	}
	if r.URL.Path == root+"/records" {
		rows, _ := c.since(after)
		respond(w, map[string]any{"records": rows})
		return
	}
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "text/event-stream")
		return
	}
	stream := sse.NewWriter(w)
	if stream.Ping() != nil {
		return
	}
	// A stalled client blocks the synchronous write below, so cancellation
	// (including Console.Close) must expire the write deadline to release it.
	// Registered after the first frame, which lifts the deadline: an already
	// cancelled context fires this at once. Cleanup waits for a started
	// callback so controller use stays inside the handler lifetime.
	controller := http.NewResponseController(w)
	released := make(chan struct{})
	stop := context.AfterFunc(r.Context(), func() {
		defer close(released)
		_ = controller.SetWriteDeadline(time.Now())
	})
	defer func() {
		if !stop() {
			<-released
		}
	}()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		rows, changed := c.since(after)
		for _, s := range rows {
			if stream.Send(entity.StreamEvent{ID: strconv.FormatUint(s.Sequence, 10), Name: "record", Data: s}) != nil {
				return
			}
			after = s.Sequence
		}
		select {
		case <-changed:
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if stream.Ping() != nil {
				return
			}
		}
	}
}
