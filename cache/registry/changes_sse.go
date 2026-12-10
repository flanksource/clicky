package registry

import (
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/entity"
	"github.com/flanksource/clicky/sse"
)

const changePageSize = 100

func (r *Registry) serveChanges(w http.ResponseWriter, req *http.Request) {
	res := r.get(req.PathValue("resource"))
	if res != nil && res.changes == nil {
		// The literal route shadows {id}, so a resource without a feed still
		// owns a record whose id is "changes".
		r.lookup(w, req, res, "changes")
		return
	}
	if res == nil {
		http.NotFound(w, req)
		return
	}
	feed, err := res.changes(requestContext(req))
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
