package query

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/maypok86/otter/v2"
)

const maxPageSize = 1000

var fieldName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

type Query struct {
	filters    *filterProgram
	dateBounds map[string]time.Time
	columns    []column
	order      []ordering
	offset     int
	limit      int
}

type column struct{ name, alias string }

type ordering struct {
	field      string
	descending bool
	nullsFirst bool
}

// Invalid identifies a malformed query or an operand that does not match the
// type of the field on which it is used.
type Invalid struct{ Message string }

func (e *Invalid) Error() string { return e.Message }

func invalid(format string, args ...any) error {
	return &Invalid{Message: fmt.Sprintf(format, args...)}
}

func Parse(ctx context.Context, params url.Values) (Query, error) {
	return parseAt(ctx, params, time.Now())
}

func parseAt(ctx context.Context, params url.Values, now time.Time) (Query, error) {
	q := Query{limit: maxPageSize}
	filters := make(url.Values)
	for field, values := range params {
		switch field {
		case "select", "order", "limit", "offset":
			if len(values) != 1 {
				return Query{}, invalid("%s requires one value", field)
			}
			if err := q.parseOption(field, values[0]); err != nil {
				return Query{}, err
			}
		default:
			filters[field] = values
		}
	}
	if key := filters.Encode(); key != "" {
		var err error
		q.filters, err = filterPrograms.Get(ctx, key, otter.LoaderFunc[string, *filterProgram](func(_ context.Context, _ string) (*filterProgram, error) {
			return parseFilters(filters)
		}))
		if err != nil {
			return Query{}, err
		}
		q.bindDateBounds(now)
	}
	return q, nil
}

func parseFilters(filters url.Values) (*filterProgram, error) {
	var predicates []predicate
	for _, field := range slices.Sorted(maps.Keys(filters)) {
		if name, shorthand := strings.CutSuffix(field, ".filter"); shorthand {
			terms, err := parseShorthand(name, filters[field])
			if err != nil {
				return nil, err
			}
			predicates = append(predicates, terms...)
			continue
		}
		for _, value := range filters[field] {
			filter, err := parsePredicate(field, value, 0)
			if err != nil {
				return nil, err
			}
			predicates = append(predicates, filter)
		}
	}
	if len(predicates) == 0 {
		return nil, nil
	}
	return compileFilters(predicates)
}

func (q *Query) parseOption(field, value string) error {
	switch field {
	case "limit", "offset":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 || (field == "limit" && n > maxPageSize) {
			return invalid("invalid %s %q", field, value)
		}
		if field == "limit" {
			q.limit = n
		} else {
			q.offset = n
		}
	case "select":
		if value == "*" {
			return nil
		}
		aliases := make(map[string]bool)
		for item := range strings.SplitSeq(value, ",") {
			alias, name, hasAlias := strings.Cut(item, ":")
			if !hasAlias {
				name = alias
			}
			if !fieldName.MatchString(name) || !fieldName.MatchString(alias) || aliases[alias] {
				return invalid("invalid or duplicate projection %q", item)
			}
			aliases[alias] = true
			q.columns = append(q.columns, column{name: name, alias: alias})
		}
	case "order":
		for item := range strings.SplitSeq(value, ",") {
			order, err := parseOrdering(item)
			if err != nil {
				return err
			}
			q.order = append(q.order, order)
		}
	}
	return nil
}

func parseOrdering(item string) (ordering, error) {
	field, direction, _ := strings.Cut(item, ".")
	order := ordering{field: field}
	if !fieldName.MatchString(field) {
		return ordering{}, invalid("invalid order field %q", field)
	}
	if direction, has := strings.CutPrefix(direction, "desc."); has {
		order.descending, order.nullsFirst = true, true
		return order.withNulls(direction)
	}
	switch direction {
	case "", "asc":
		if item != field && direction == "" {
			return ordering{}, invalid("invalid order %q", item)
		}
		return order, nil
	case "desc":
		order.descending, order.nullsFirst = true, true
		return order, nil
	}
	return order.withNulls(strings.TrimPrefix(direction, "asc."))
}

func (o ordering) withNulls(value string) (ordering, error) {
	switch value {
	case "nullsfirst":
		o.nullsFirst = true
	case "nullslast":
		o.nullsFirst = false
	default:
		return ordering{}, invalid("invalid order modifier %q", value)
	}
	return o, nil
}

// splitList handles the parentheses of groups and in-lists, plus quoted
// values containing commas or parentheses. The URL parser has decoded escapes.
func splitList(value string) ([]string, error) {
	inner, ok := strings.CutPrefix(value, "(")
	if !ok || !strings.HasSuffix(inner, ")") {
		return nil, invalid("expected a parenthesized list")
	}
	inner = inner[:len(inner)-1]
	var items []string
	start, depth := 0, 0
	quoted, escaped := false, false
	for i, r := range inner {
		switch {
		case escaped:
			escaped = false
		case quoted && r == '\\':
			escaped = true
		case r == '"':
			quoted = !quoted
		case quoted:
		case r == '(':
			depth++
		case r == ')':
			depth--
			if depth < 0 {
				return nil, invalid("unbalanced parentheses in list")
			}
		case r == ',' && depth == 0:
			items = append(items, strings.TrimSpace(inner[start:i]))
			start = i + 1
		}
	}
	if quoted || depth != 0 {
		return nil, invalid("unterminated quote or group in list")
	}
	items = append(items, strings.TrimSpace(inner[start:]))
	if slices.Contains(items, "") {
		return nil, invalid("empty item in list")
	}
	return items, nil
}

func literal(value string) (string, error) {
	if !strings.Contains(value, `"`) {
		return value, nil
	}
	var decoded string
	decoded, err := strconv.Unquote(value)
	if err != nil || !strings.HasPrefix(value, `"`) {
		return "", invalid("invalid quoted value %q", value)
	}
	return decoded, nil
}
