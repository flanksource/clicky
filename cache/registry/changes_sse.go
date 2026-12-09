package registry

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/entity"
	"github.com/flanksource/clicky/sse"
)

const changePageSize = 100

// RegisterChanges enables GET {prefix}/{name}/changes for a registered query
// resource. Source authorizes the request and binds it to a scope's changelog.
func (r *Registry) RegisterChanges(name string, source func(*http.Request) (cache.ChangeFeed, error)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sources[name] == nil || source == nil {
		return fmt.Errorf("cache changes require a registered resource and a change source")
	}
	if r.changes[name] != nil {
		return fmt.Errorf("cache changes already registered for %q", name)
	}
	if r.changes == nil {
		r.changes = make(map[string]func(*http.Request) (cache.ChangeFeed, error))
	}
	r.changes[name] = source
	return nil
}

func (r *Registry) serveChanges(w http.ResponseWriter, req *http.Request) {
	r.mu.RLock()
	source := r.changes[req.PathValue("resource")]
	r.mu.RUnlock()
	if source == nil {
		http.NotFound(w, req)
		return
	}
	feed, err := source(req)
	if err != nil {
		writeQueryError(w, err)
		return
	}
	after := req.Header.Get("Last-Event-ID")
	if after == "" {
		params, err := url.ParseQuery(req.URL.RawQuery)
		if err != nil || len(params["after"]) > 1 {
			http.Error(w, "invalid change query parameters", http.StatusBadRequest)
			return
		}
		after = params.Get("after")
	}
	first, next, err := feed.ReadPage(req.Context(), after, changePageSize)
	if err != nil {
		switch {
		case errors.Is(err, cache.ErrInvalidChangeCursor):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case errors.Is(err, cache.ErrChangeCursorExpired):
			http.Error(w, err.Error(), http.StatusGone)
		default:
			writeQueryError(w, err)
		}
		return
	}
	if req.Method == http.MethodHead {
		w.Header().Set("Content-Type", "text/event-stream")
		return
	}
	stream := sse.NewWriter(w)
	if len(first) == 0 && stream.Ping() != nil {
		return
	}
	if err := sendChanges(stream, first); err != nil {
		return
	}
	followChanges(req, stream, feed, next)
}

func followChanges(req *http.Request, stream *sse.Writer, feed cache.ChangeFeed, after string) {
	poll := time.NewTicker(250 * time.Millisecond)
	defer poll.Stop()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	ctx := req.Context()
	for ctx.Err() == nil {
		entries, next, err := feed.ReadPage(ctx, after, changePageSize)
		if err != nil {
			if errors.Is(err, cache.ErrChangeCursorExpired) {
				_ = stream.Send(entity.StreamEvent{Name: "reset", Data: "change cursor expired"})
			}
			return
		}
		if err := sendChanges(stream, entries); err != nil {
			return
		}
		if next != after {
			after = next
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			if stream.Ping() != nil {
				return
			}
		case <-poll.C:
		}
	}
}

func sendChanges(stream *sse.Writer, entries []cache.ChangeEntry) error {
	for _, entry := range entries {
		if err := stream.Send(entity.StreamEvent{ID: entry.Cursor, Name: string(entry.Change.Kind), Data: entry.Change}); err != nil {
			return err
		}
	}
	return nil
}
