// Package registry exposes cache resources over HTTP with CEL-backed filters.
// Register a resource with NewResource, the way entity.NewEntity registers an
// entity, and mount the registry once with RegisterRoutes.
package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/flanksource/clicky/cache/internal/query"
	"github.com/flanksource/clicky/route"
	"github.com/flanksource/clicky/rpc"
	rpchttp "github.com/flanksource/clicky/rpc/http"
)

// Registry holds named cache resources. Its zero value is ready to use, and
// registration and queries are safe to perform concurrently.
type Registry struct {
	mu        sync.RWMutex
	resources map[string]*resource
}

// Default is the registry NewResource(...).Register() adds to and the
// package-level RegisterRoutes mounts.
var Default = &Registry{}

// ResourceInfo describes a registered resource.
type ResourceInfo struct {
	Name string
	// Type is the row type the resource yields.
	Type reflect.Type
	// Lookup and Changes report whether GET {resource}/{id} and
	// GET {resource}/changes are served.
	Lookup  bool
	Changes bool
}

var resourceName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_-]*$`)

// Add registers a built resource. A name may be registered once.
func (r *Registry) Add(res Resource) error {
	if res.r == nil {
		return errors.New("cache registry: resource was not built")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.resources[res.r.info.Name]; exists {
		return fmt.Errorf("cache resource %q already registered", res.r.info.Name)
	}
	if r.resources == nil {
		r.resources = make(map[string]*resource)
	}
	r.resources[res.r.info.Name] = res.r
	return nil
}

// Names returns the registered resource names in lexical order.
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Sorted(maps.Keys(r.resources))
}

// Resources describes every registered resource, in name order.
func (r *Registry) Resources() []ResourceInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ResourceInfo, 0, len(r.resources))
	for _, name := range slices.Sorted(maps.Keys(r.resources)) {
		out = append(out, r.resources[name].info)
	}
	return out
}

// Resource describes the resource registered as name.
func (r *Registry) Resource(name string) (ResourceInfo, bool) {
	res := r.get(name)
	if res == nil {
		return ResourceInfo{}, false
	}
	return res.info, true
}

func (r *Registry) get(name string) *resource {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.resources[name]
}

// GetResources describes every resource in Default.
func GetResources() []ResourceInfo { return Default.Resources() }

// GetResource describes the resource registered in Default as name.
func GetResource(name string) (ResourceInfo, bool) { return Default.Resource(name) }

// RegisterRoutes mounts Default at prefix.
func RegisterRoutes(router *route.Router, prefix string) { Default.RegisterRoutes(router, prefix) }

// RegisterRoutes mounts, for every resource registered now or later:
//
//	GET prefix/{resource}          rows, filtered, ordered and paged by the query
//	GET prefix/{resource}/{id}     one row, when the resource has a lookup
//	GET prefix/{resource}/changes  its change feed as SSE, when it has one
//
// Mount on a router with the application's usual authentication middleware.
// Sources run in the request's context, which carries the request itself for
// rpc.RequestFromContext.
func (r *Registry) RegisterRoutes(router *route.Router, prefix string) {
	resource := strings.TrimSuffix(prefix, "/") + "/{resource}"
	router.RawFunc("GET "+resource, r.serve,
		route.Meta{Entity: "cache", Verb: "query", IDParam: "resource", ReadOnly: true})
	router.RawFunc("GET "+resource+"/{id}", r.serveLookup,
		route.Meta{Entity: "cache", Verb: "get", IDParam: "resource", ReadOnly: true})
	router.RawFunc("GET "+resource+"/changes", r.ServeChanges,
		route.Meta{Entity: "cache", Verb: "changes", IDParam: "resource", ReadOnly: true})
}

func requestContext(req *http.Request) context.Context {
	return rpc.ContextWithRequest(req.Context(), req)
}

func (r *Registry) serve(w http.ResponseWriter, req *http.Request) {
	rpchttp.RecordRequestSetup(req.Context())
	w.Header().Set("Cache-Control", "private, no-store")
	res := r.get(req.PathValue("resource"))
	if res == nil {
		http.NotFound(w, req)
		return
	}
	ctx := requestContext(req)
	stopParse := rpchttp.TrackUnmeasured(ctx, "query.parse")
	params, err := url.ParseQuery(req.URL.RawQuery)
	if err != nil {
		stopParse()
		http.Error(w, "invalid cache query parameters", http.StatusBadRequest)
		return
	}
	parsed, err := query.Parse(ctx, params)
	stopParse()
	if err != nil {
		writeQueryError(w, err)
		return
	}
	var cursor *string
	if res.changes != nil {
		// Read before the rows, so a change made while they are read is
		// after the cursor: a client that subscribes from it misses none.
		position, err := ChangeCursor(ctx, res.changes)
		if err != nil && !errors.Is(err, fs.ErrPermission) {
			writeQueryError(w, err)
			return
		}
		if err == nil {
			cursor = &position
		}
	}
	result, err := res.rows(ctx, parsed)
	if err != nil {
		writeQueryError(w, err)
		return
	}
	if cursor != nil {
		w.Header().Set(ChangeCursorHeader, *cursor)
	}
	writeQueryResult(w, req, result)
}

// ChangeCursorHeader carries, on a resource's rows, the cursor of its change
// feed as it stood before they were read. Subscribe to prefix/{resource}/changes
// with ?after=<cursor> to receive exactly the changes the rows may not show.
const ChangeCursorHeader = "X-Change-Cursor"

// ChangeCursor captures the tail of each authorized stream before reading
// rows. An empty unpartitioned log returns an empty cursor.
func ChangeCursor(ctx context.Context, changes ChangesFunc) (string, error) {
	feed, err := changes(ctx)
	if err != nil {
		return "", err
	}
	return feed.SnapshotCursor(ctx)
}

func (r *Registry) serveLookup(w http.ResponseWriter, req *http.Request) {
	rpchttp.RecordRequestSetup(req.Context())
	stopLookup := rpchttp.TrackUnmeasured(req.Context(), "cache.lookup")
	w.Header().Set("Cache-Control", "private, no-store")
	res := r.get(req.PathValue("resource"))
	if res == nil || res.lookup == nil {
		stopLookup()
		http.NotFound(w, req)
		return
	}
	row, err := res.lookup(requestContext(req), req.PathValue("id"))
	stopLookup()
	if err != nil {
		writeQueryError(w, err)
		return
	}
	stopEncode := rpchttp.TrackUnmeasured(req.Context(), "response.encode")
	data, err := json.Marshal(row)
	stopEncode()
	if err != nil {
		writeQueryError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if req.Method != http.MethodHead {
		_, _ = w.Write(append(data, '\n'))
	}
}

func writeQueryError(w http.ResponseWriter, err error) {
	var invalid *query.Invalid
	switch {
	case errors.As(err, &invalid):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, fs.ErrPermission):
		http.Error(w, "forbidden", http.StatusForbidden)
	case errors.Is(err, fs.ErrNotExist):
		http.Error(w, "not found", http.StatusNotFound)
	default:
		http.Error(w, "cache query failed", http.StatusInternalServerError)
	}
}

func writeQueryResult(w http.ResponseWriter, req *http.Request, result query.Result) {
	var data []byte
	if req.Method != http.MethodHead {
		var err error
		stopEncode := rpchttp.TrackUnmeasured(req.Context(), "response.encode")
		data, err = json.Marshal(result.Rows)
		stopEncode()
		if err != nil {
			writeQueryError(w, err)
			return
		}
	}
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
	if data != nil {
		_, _ = w.Write(append(data, '\n'))
	}
}
