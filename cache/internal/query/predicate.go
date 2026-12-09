package query

import (
	"math/big"
	"regexp"
	"strings"

	"github.com/timberio/go-datemath"
)

type predicate struct {
	field, op string
	negate    bool
	args      []operand
	match     func(string) bool
	date      *datemath.Expression
	children  []predicate
}

type operand struct {
	text   string
	number *big.Rat
}

func parsePredicate(field, expression string, depth int) (predicate, error) {
	if depth > 16 {
		return predicate{}, invalid("filter nesting exceeds 16 levels")
	}
	name, negate := strings.CutPrefix(field, "not.")
	if name == "and" || name == "or" {
		return parseGroup(name, expression, negate, depth)
	}
	if negate || !fieldName.MatchString(field) {
		return predicate{}, invalid("invalid filter field %q", field)
	}
	expression, negate = strings.CutPrefix(expression, "not.")
	op, operand, ok := strings.Cut(expression, ".")
	if !ok {
		return predicate{}, invalid("filter %q requires an operator and value", field)
	}
	p := predicate{field: field, op: op, negate: negate}
	if err := p.parseOperand(operand); err != nil {
		return predicate{}, err
	}
	return p, nil
}

func parseGroup(name, expression string, negate bool, depth int) (predicate, error) {
	items, err := splitList(expression)
	if err != nil {
		return predicate{}, err
	}
	p := predicate{op: name, negate: negate, children: make([]predicate, 0, len(items))}
	for _, item := range items {
		child, err := parseGroupMember(item, depth+1)
		if err != nil {
			return predicate{}, err
		}
		p.children = append(p.children, child)
	}
	return p, nil
}

func parseGroupMember(item string, depth int) (predicate, error) {
	body, negated := strings.CutPrefix(item, "not.")
	group, contents, grouped := strings.Cut(body, "(")
	if grouped && (group == "and" || group == "or") {
		if negated {
			group = "not." + group
		}
		return parsePredicate(group, "("+contents, depth)
	}
	field, value, ok := strings.Cut(item, ".")
	if !ok {
		return predicate{}, invalid("invalid filter %q", item)
	}
	return parsePredicate(field, value, depth)
}

func (p *predicate) parseOperand(raw string) error {
	if p.op == "in" {
		args, err := splitList(raw)
		if err != nil {
			return err
		}
		for _, arg := range args {
			value, err := literal(arg)
			if err != nil {
				return err
			}
			p.args = append(p.args, operand{text: value, number: parseNumber(value)})
		}
		return nil
	}
	arg, err := literal(raw)
	if err != nil {
		return err
	}
	p.args = []operand{{text: arg}}
	switch p.op {
	case "eq", "neq", "gt", "gte", "lt", "lte":
		p.args[0].number = parseNumber(arg)
	case "is":
		switch arg {
		case "null", "not_null", "true", "false", "unknown":
		default:
			return invalid("invalid is operand %q", arg)
		}
	case "like", "ilike":
		pattern, err := likePattern(arg, p.op == "ilike")
		if err != nil {
			return err
		}
		p.match = pattern.MatchString
	default:
		return invalid("unsupported filter operator %q", p.op)
	}
	return nil
}

func likePattern(arg string, fold bool) (*regexp.Regexp, error) {
	var pattern strings.Builder
	pattern.WriteString(`(?s`)
	if fold {
		pattern.WriteByte('i')
	}
	pattern.WriteString(`)\A`)
	escaped := false
	for _, r := range arg {
		switch {
		case escaped:
			pattern.WriteString(regexp.QuoteMeta(string(r)))
			escaped = false
		case r == '\\':
			escaped = true
		case r == '%' || r == '*':
			pattern.WriteString(".*")
		case r == '_':
			pattern.WriteByte('.')
		default:
			pattern.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	if escaped {
		return nil, invalid("LIKE pattern ends with an escape")
	}
	pattern.WriteString(`\z`)
	return regexp.Compile(pattern.String())
}
