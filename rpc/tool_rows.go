package rpc

import (
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/url"
	"reflect"
	"strconv"

	"github.com/flanksource/clicky/api"
	"github.com/flanksource/clicky/entity"
)

// noticedRows are script rows that can say what the script did not get to see.
// notice is read after the rows are closed.
type noticedRows interface {
	ScriptRows
	notice() string
}

// openScriptRows returns every row a list operation matches, read as the script
// asks for them. An explicit limit caps the rows.
func (e *CommandExecutor) openScriptRows(op *RPCOperation, req *ExecutionRequest) (noticedRows, error) {
	limit, err := intFlag(req.Flags, "limit")
	if err != nil {
		return nil, err
	}
	if op.PagedFunc != nil {
		return e.openExportRows(op, req, limit)
	}
	offset, err := intFlag(req.Flags, "offset")
	if err != nil {
		return nil, err
	}
	rows := &walkedRows{operation: op.Name, limit: limit, offset: offset, takesOffset: takesFlag(op, "offset"), total: -1}
	rows.fetch = func(offset int) (any, error) {
		call := *req
		call.Flags = maps.Clone(req.Flags)
		if offset > 0 {
			call.Flags["offset"] = strconv.Itoa(offset)
		}
		return e.executeForScript(op, &call)
	}
	rows.selfLimit = limit
	if property, declared := op.Schema.Properties["limit"]; declared && limit == 0 && property.Default != nil {
		// A default that is not a number is not a row count.
		rows.selfLimit, _ = strconv.Atoi(fmt.Sprint(property.Default))
	}
	return rows, nil
}

func intFlag(flags map[string]string, name string) (int, error) {
	text := flags[name]
	if text == "" {
		return 0, nil
	}
	value, err := strconv.Atoi(text)
	if err != nil || value < 0 {
		return 0, fmt.Errorf("%s must be zero or greater, got %q", name, text)
	}
	return value, nil
}

func takesFlag(op *RPCOperation, name string) bool {
	if _, declared := op.Schema.Properties[name]; declared {
		return true
	}
	for _, param := range op.Parameters {
		if param.Name == name {
			return true
		}
	}
	return false
}

// exportRows is a PagedFunc's scope=all export.
type exportRows struct {
	*boundedRows
	response entity.PageResponse
}

func (e *CommandExecutor) openExportRows(op *RPCOperation, req *ExecutionRequest, limit int) (noticedRows, error) {
	call := *req
	if _, err := e.bindWorkingDir(op, &call); err != nil {
		return nil, err
	}
	call.Flags = maps.Clone(call.Flags)
	for _, name := range []string{"cursor", "offset"} {
		if value := call.Flags[name]; value != "" && value != "0" {
			return nil, fmt.Errorf("%s reads every row from the start: drop %s", ScriptParam, name)
		}
	}
	for _, name := range []string{"cursor", "offset", "limit", "scope", "format"} {
		delete(call.Flags, name)
	}
	query := url.Values{"scope": {entity.ScopeAll}, "format": {entity.DefaultExportFormat}}
	page, err := entity.ParsePageRequest(&http.Request{URL: &url.URL{RawQuery: query.Encode()}}, entity.PageLimits{})
	if err != nil {
		return nil, err
	}
	response, err := op.PagedFunc(call.ctx(), page, call.Flags)
	if err != nil {
		return nil, fmt.Errorf("execute %s: %w", op.Name, err)
	}
	if response.Rows == nil {
		return nil, fmt.Errorf("operation %s returned no row iterator", op.Name)
	}
	bound := math.MaxInt
	for _, cap := range []int{limit, response.Ceiling} {
		if cap > 0 {
			bound = min(bound, cap)
		}
	}
	return &exportRows{boundedRows: &boundedRows{RowIterator: response.Rows, limit: bound}, response: response}, nil
}

func (r *exportRows) Row() any { return r.boundedRows.Row() }

func (r *exportRows) notice() string {
	if !r.truncated && !r.response.Truncated {
		return ""
	}
	if total := r.response.Total; total != nil && total.Exact {
		return readNotice(r.delivered, total.Value)
	}
	return readNotice(r.delivered, -1)
}

// walkedRows reads a list that answers one page per call by asking for the page
// after the rows it has received. It fails rather than end early, because a
// script cannot tell a short list from a complete one.
type walkedRows struct {
	operation   string
	fetch       func(offset int) (any, error)
	limit       int
	offset      int
	takesOffset bool
	// selfLimit is the limit the operation applies to a list it does not page.
	selfLimit int

	page     reflect.Value
	index    int
	read     int
	pageSize int
	total    int64
	paged    bool
	fetched  bool

	truncated  bool
	firstTotal int64
	err        error
	closed     bool
}

func (r *walkedRows) Next() bool {
	if r.err != nil || r.closed {
		return false
	}
	if r.limit > 0 && r.read >= r.limit {
		r.truncated = r.index < r.page.Len() || r.hasNextPage()
		return false
	}
	if !r.fetched || (r.index >= r.page.Len() && r.hasNextPage()) {
		if r.err = r.load(); r.err != nil {
			return false
		}
	}
	if r.index >= r.page.Len() {
		return false
	}
	r.index++
	r.read++
	return true
}

func (r *walkedRows) hasNextPage() bool {
	switch {
	case !r.paged:
		return false
	case r.total >= 0:
		return int64(r.offset+r.read) < r.total
	default:
		return r.page.Len() > 0 && r.page.Len() >= r.pageSize
	}
}

func (r *walkedRows) load() error {
	position := r.offset + r.read
	if r.fetched && !r.takesOffset {
		return fmt.Errorf("%s has more than the %d rows it returned, but takes no offset to read them with: narrow the filters", r.operation, r.read)
	}
	data, err := r.fetch(position)
	if err != nil {
		return err
	}
	rows := data
	if paged, ok := data.(api.Paged); ok {
		meta := paged.PageMetadata()
		if r.fetched && meta.Offset != position {
			return fmt.Errorf("%s was asked for rows from offset %d but answered from %d", r.operation, position, meta.Offset)
		}
		if !r.fetched {
			r.firstTotal = meta.Total
		}
		r.paged, r.total, r.pageSize = true, meta.Total, meta.Limit
		rows = paged.PageRows()
	}
	if r.page, err = rowSlice(rows); err != nil {
		return fmt.Errorf("%s: %w", r.operation, err)
	}
	r.fetched, r.index = true, 0
	if r.page.Len() == 0 && r.total >= 0 && r.hasNextPage() {
		return fmt.Errorf("%s returned no rows at offset %d of %d", r.operation, position, r.total)
	}
	return nil
}

func rowSlice(rows any) (reflect.Value, error) {
	value := reflect.ValueOf(rows)
	for value.Kind() == reflect.Pointer && !value.IsNil() {
		value = value.Elem()
	}
	switch {
	case !value.IsValid():
		return reflect.ValueOf([]any{}), nil
	case value.Kind() == reflect.Slice, value.Kind() == reflect.Array:
		return value, nil
	}
	return reflect.Value{}, fmt.Errorf("expected a list of rows, got %T", rows)
}

func (r *walkedRows) Row() any   { return r.page.Index(r.index - 1).Interface() }
func (r *walkedRows) Err() error { return r.err }
func (r *walkedRows) Close() error {
	r.closed = true
	return nil
}

func (r *walkedRows) notice() string {
	switch {
	case r.truncated && r.total >= 0:
		return readNotice(r.read, r.total)
	case r.truncated:
		return readNotice(r.read, -1)
	case r.fetched && !r.paged && r.selfLimit > 0 && r.read >= r.selfLimit:
		return fmt.Sprintf("script read %d rows, the limit of this tool, which reports no total: more rows may exist", r.read)
	case r.paged && r.total != r.firstTotal:
		return fmt.Sprintf("the number of matching rows changed from %d to %d while the script read them: a row may be missing or counted twice", r.firstTotal, r.total)
	}
	return ""
}

func readNotice(read int, total int64) string {
	if total < 0 {
		return fmt.Sprintf("script read %d rows: more rows exist", read)
	}
	return fmt.Sprintf("script read %d of %d rows", read, total)
}
