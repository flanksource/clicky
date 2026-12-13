package registry

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/entity"
	"github.com/flanksource/clicky/sse"
)

const changePageSize = 100

// ServeChanges streams the authorized feed selected by the resource path variable.
func (r *Registry) ServeChanges(w http.ResponseWriter, req *http.Request) {
	res := r.get(req.PathValue("resource"))
	if res == nil || res.changes == nil {
		http.NotFound(w, req)
		return
	}
	StreamChanges(w, req, res.changes)
}

// StreamChanges serves a resource's authorized changelog as SSE. Partitioned
// feeds recheck permissions on heartbeat, even while draining a backlog.
func StreamChanges(w http.ResponseWriter, req *http.Request, changes ChangesFunc) {
	ctx := requestContext(req)
	feed, err := changes(ctx)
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
	if req.Method == http.MethodHead && after == "" {
		cursor, err := feed.SnapshotCursor(ctx)
		if err != nil {
			writeQueryError(w, err)
			return
		}
		w.Header().Set(ChangeCursorHeader, cursor)
		w.Header().Set("Content-Type", "text/event-stream")
		return
	}
	first, next, err := feed.ReadPage(ctx, after, changePageSize)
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
	followChanges(ctx, stream, changes, feed, next)
}

func followChanges(ctx context.Context, stream *sse.Writer, changes ChangesFunc, feed cache.ChangeFeed, after string) {
	poll := time.NewTicker(250 * time.Millisecond)
	defer poll.Stop()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for ctx.Err() == nil {
		select {
		case <-heartbeat.C:
			var ok bool
			if feed, ok = changesHeartbeat(ctx, stream, changes, feed); !ok {
				return
			}
		default:
		}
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
			var ok bool
			if feed, ok = changesHeartbeat(ctx, stream, changes, feed); !ok {
				return
			}
		case <-poll.C:
		}
	}
}

func changesHeartbeat(ctx context.Context, stream *sse.Writer, changes ChangesFunc, feed cache.ChangeFeed) (cache.ChangeFeed, bool) {
	if !feed.IsPartitioned() {
		return feed, stream.Ping() == nil
	}
	fresh, err := changes(ctx)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			_ = sendChangeReset(stream, "", cache.ChangeReset{Reason: "permissions"})
		}
		return feed, false
	}
	if !feed.SamePartitionAuthorization(fresh) {
		cursor, err := fresh.SnapshotCursor(ctx)
		if err == nil {
			_ = sendChangeReset(stream, cursor, cache.ChangeReset{Reason: "permissions"})
		}
		return fresh, false
	}
	return fresh, stream.Ping() == nil
}

func sendChanges(stream *sse.Writer, entries []cache.ChangeEntry) error {
	for _, entry := range entries {
		if entry.Reset != nil {
			if err := sendChangeReset(stream, entry.Cursor, *entry.Reset); err != nil {
				return err
			}
			continue
		}
		if err := stream.Send(entity.StreamEvent{ID: entry.Cursor, Name: string(entry.Change.Kind), Data: entry.Change}); err != nil {
			return err
		}
	}
	return nil
}

func sendChangeReset(stream *sse.Writer, cursor string, reset cache.ChangeReset) error {
	return stream.Send(entity.StreamEvent{ID: cursor, Name: "reset", Data: reset})
}
