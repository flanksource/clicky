package query

import "strings"

var matchItemComma = strings.NewReplacer("%2C", ",", "%2c", ",")

func parseShorthand(field string, values []string) ([]predicate, error) {
	if !fieldName.MatchString(field) {
		return nil, invalid("invalid filter field %q", field)
	}
	if isTimestampField(field) {
		return parseDateBounds(field, values)
	}
	return parseMatchItems(field, values), nil
}

func parseMatchItems(field string, values []string) []predicate {
	var includes, excludes []predicate
	for _, value := range values {
		for item := range strings.SplitSeq(value, ",") {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			// The query is already URL-decoded. Unescape the list delimiter after splitting.
			pattern, negate := strings.CutPrefix(matchItemComma.Replace(item), "!")
			entry := predicate{field: field, op: "match", negate: negate, match: compileMatchItem(pattern)}
			if negate {
				excludes = append(excludes, entry)
			} else {
				includes = append(includes, entry)
			}
		}
	}
	if len(includes) != 0 {
		excludes = append(excludes, predicate{op: "or", children: includes})
	}
	return excludes
}

func compileMatchItem(pattern string) func(string) bool {
	if pattern == "*" {
		return func(string) bool { return true }
	}
	left, leading := strings.CutPrefix(strings.ToLower(pattern), "*")
	text, trailing := strings.CutSuffix(left, "*")
	switch {
	case leading && trailing:
		return func(value string) bool { return strings.Contains(strings.ToLower(value), text) }
	case leading:
		return func(value string) bool { return strings.HasSuffix(strings.ToLower(value), text) }
	case trailing:
		return func(value string) bool { return strings.HasPrefix(strings.ToLower(value), text) }
	default:
		return func(value string) bool { return strings.ToLower(value) == text }
	}
}
