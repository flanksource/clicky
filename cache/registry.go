package cache

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/flanksource/clicky/cache/internal/query"
	"github.com/flanksource/clicky/route"
)

// Registry exposes explicitly registered cache resources. Its zero value is
// ready to use, and registration and queries are safe to perform concurrently.
type Registry struct {
	mu      sync.RWMutex
	sources map[string]rowSource
	changes map[string]func(*http.Request) (ChangeFeed, error)
}

type rowSource func(*http.Request) (iter.Seq2[json.RawMessage, error], error)

var resourceName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_-]*$`)

// RegisterRows registers a source of JSON objects. The source must authorize
// the request and return only rows the caller may read. To deny an authorized
// resource lookup, return an error wrapping fs.ErrPermission.
func RegisterRows[T any](registry *Registry, name string, source func(*http.Request) (iter.Seq2[T, error], error)) error {
	if registry == nil || !resourceName.MatchString(name) || source == nil {
		return fmt.Errorf("cache registration requires a registry, a valid name, and a source")
	}
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if _, exists := registry.sources[name]; exists {
		return fmt.Errorf("cache resource %q already registered", name)
	}
	if registry.sources == nil {
		registry.sources = make(map[string]rowSource)
	}
	registry.sources[name] = func(r *http.Request) (iter.Seq2[json.RawMessage, error], error) {
		rows, err := source(r)
		if err != nil {
			return nil, err
		}
		if rows == nil {
			return nil, fmt.Errorf("cache resource %q returned a nil row iterator", name)
		}
		return jsonRows(rows), nil
	}
	return nil
}

func jsonRows[T any](rows iter.Seq2[T, error]) iter.Seq2[json.RawMessage, error] {
	return func(yield func(json.RawMessage, error) bool) {
		for row, err := range rows {
			if err != nil {
				yield(nil, err)
				return
			}
			raw, err := json.Marshal(row)
			if !yield(raw, err) || err != nil {
				return
			}
		}
	}
}

// Names returns the registered resource names in lexical order.
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Sorted(maps.Keys(r.sources))
}

// RegisterRoutes mounts GET and HEAD at prefix/{resource}. Mount on a router
// with the application's usual authentication middleware.
func (r *Registry) RegisterRoutes(router *route.Router, prefix string) {
	resource := strings.TrimSuffix(prefix, "/") + "/{resource}"
	router.RawFunc("GET "+resource, r.serve,
		route.Meta{Entity: "cache", Verb: "query", IDParam: "resource", ReadOnly: true})
	router.RawFunc("GET "+resource+"/changes", r.serveChanges,
		route.Meta{Entity: "cache", Verb: "changes", IDParam: "resource", ReadOnly: true})
}

func (r *Registry) serve(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	r.mu.RLock()
	source := r.sources[req.PathValue("resource")]
	r.mu.RUnlock()
	if source == nil {
		http.NotFound(w, req)
		return
	}
	params, err := url.ParseQuery(req.URL.RawQuery)
	if err != nil {
		http.Error(w, "invalid cache query parameters", http.StatusBadRequest)
		return
	}
	parsed, err := query.Parse(params)
	if err != nil {
		writeQueryError(w, err)
		return
	}
	rows, err := source(req)
	if err != nil {
		writeQueryError(w, err)
		return
	}
	result, err := parsed.Run(req.Context(), rows)
	if err != nil {
		writeQueryError(w, err)
		return
	}
	writeQueryResult(w, req, result)
}

func writeQueryError(w http.ResponseWriter, err error) {
	var invalid *query.Invalid
	switch {
	case errors.As(err, &invalid):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, fs.ErrPermission):
		http.Error(w, "forbidden", http.StatusForbidden)
	default:
		http.Error(w, "cache query failed", http.StatusInternalServerError)
	}
}

func writeQueryResult(w http.ResponseWriter, req *http.Request, result query.Result) {
	status, length := http.StatusOK, len(result.Rows)
	count := "*"
	for _, header := range req.Header.Values("Prefer") {
		for pref := range strings.SplitSeq(header, ",") {
			if strings.TrimSpace(pref) == "count=exact" {
				count = strconv.Itoa(result.Total)
				w.Header().Set("Preference-Applied", "count=exact")
				if length > 0 && length < result.Total {
					status = http.StatusPartialContent
				}
			}
		}
	}
	interval := "*"
	if length > 0 {
		interval = fmt.Sprintf("%d-%d", result.Offset, result.Offset+length-1)
	}
	w.Header().Set("Range-Unit", "items")
	w.Header().Set("Content-Range", interval+"/"+count)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if req.Method != http.MethodHead {
		_ = json.NewEncoder(w).Encode(result.Rows)
	}
}
