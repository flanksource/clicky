package query

import (
	"strings"
	"time"

	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"github.com/timberio/go-datemath"
)

func isTimestampField(field string) bool {
	switch field {
	case "acknowledged", "check_time", "closed", "created_at", "deleted_at", "end_time", "expires_at",
		"first_observed", "last_attempt", "last_login", "last_observed", "last_received", "last_runtime",
		"last_scraped_time", "last_seen", "last_transition_time", "next_runtime", "resolved", "scheduled_time",
		"silenced_at", "start_time", "time", "time_end", "time_start", "updated_at":
		return true
	default:
		return false
	}
}

func parseDateBounds(field string, values []string) ([]predicate, error) {
	bounds := make([]predicate, 0, len(values))
	for _, raw := range values {
		op := "lt"
		switch {
		case strings.HasPrefix(raw, "="):
			op, raw = "eq", raw[1:]
		case strings.HasPrefix(raw, ">"):
			op, raw = "gt", raw[1:]
		case strings.HasPrefix(raw, "<"):
			raw = raw[1:]
		}
		date, err := datemath.Parse(raw)
		if err != nil {
			return nil, invalid("invalid date math %q for field %q: %v", raw, field, err)
		}
		bounds = append(bounds, predicate{field: field, op: op, date: &date})
	}
	return bounds, nil
}

func (q *Query) bindDateBounds(now time.Time) {
	if q.filters == nil {
		return
	}
	for name, leaf := range q.filters.leaves {
		if leaf.date != nil {
			if q.dateBounds == nil {
				q.dateBounds = make(map[string]time.Time)
			}
			// The PostgREST proxy formats its filter bounds at second precision.
			q.dateBounds[name] = leaf.date.Time(datemath.WithNow(now)).Truncate(time.Second)
		}
	}
}

func (p filterLeaf) resolveDate(value any, bound time.Time) (ref.Val, error) {
	switch stamp := value.(type) {
	case time.Time:
		return types.Int(stamp.Compare(bound)), nil
	case *time.Time:
		if stamp != nil {
			return types.Int(stamp.Compare(bound)), nil
		}
		return p.missing, nil
	}
	scalar, err := comparisonValue(value)
	if err != nil {
		return nil, err
	}
	if scalar == nil {
		return p.missing, nil
	}
	if text, ok := scalar.(string); ok {
		if stamp, err := time.Parse(time.RFC3339Nano, text); err == nil {
			return types.Int(stamp.Compare(bound)), nil
		}
		if stamp, err := time.Parse(time.DateOnly, text); err == nil {
			return types.Int(stamp.Compare(bound)), nil
		}
	}
	return nil, invalid("date math requires a timestamp field, got %q", p.field)
}
