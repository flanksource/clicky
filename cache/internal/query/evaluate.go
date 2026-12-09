package query

import (
	"cmp"
	"encoding/json"
	"math/big"
	"strconv"
	"strings"
)

func (p predicate) match(row row) (truth, error) {
	var result truth
	var err error
	if p.children != nil {
		result, err = matchGroup(row, p.children, p.op == "or")
	} else {
		var value any
		value, err = comparisonValue(row.field(p.field))
		if err == nil {
			result, err = p.matchValue(value)
		}
	}
	if err != nil {
		return unknown, err
	}
	if p.negate && result != unknown {
		return matchTruth(result == no), nil
	}
	return result, nil
}

func matchGroup(row row, filters []predicate, or bool) (truth, error) {
	result := matchTruth(!or)
	for _, filter := range filters {
		m, err := filter.match(row)
		if err != nil {
			return unknown, err
		}
		if (or && m == yes) || (!or && m == no) {
			return m, nil
		}
		if m == unknown {
			result = unknown
		}
	}
	return result, nil
}

func (p predicate) matchValue(value any) (truth, error) {
	if p.op == "is" {
		switch p.args[0] {
		case "null", "unknown":
			return matchTruth(value == nil), nil
		case "not_null":
			return matchTruth(value != nil), nil
		default:
			return matchTruth(value == (p.args[0] == "true")), nil
		}
	}
	if value == nil {
		return unknown, nil
	}
	if p.pattern != nil {
		text, ok := value.(string)
		if !ok {
			return unknown, invalid("%s requires a text field, got %q", p.op, p.field)
		}
		return matchTruth(p.pattern.MatchString(text)), nil
	}
	for _, arg := range p.args {
		compared, ok := compareOperand(value, arg)
		if !ok {
			return unknown, invalid("invalid %s operand %q for field %q", p.op, arg, p.field)
		}
		if comparisonMatches(p.op, compared) {
			return yes, nil
		}
	}
	return no, nil
}

func matchTruth(value bool) truth {
	if value {
		return yes
	}
	return no
}

func compareOperand(value any, arg string) (int, bool) {
	switch v := value.(type) {
	case string:
		return strings.Compare(v, arg), true
	case bool:
		if arg != "true" && arg != "false" {
			return 0, false
		}
		return compareBools(v, arg == "true"), true
	case json.Number:
		left, right := parseNumber(string(v)), parseNumber(arg)
		if left != nil && right != nil {
			return left.Cmp(right), true
		}
	}
	return 0, false
}

func parseNumber(value string) *big.Rat {
	if value == "" || len(value) > 1024 || strings.ContainsAny(value, "/_xXpPbBoO") {
		return nil
	}
	if index := strings.IndexAny(value, "eE"); index >= 0 {
		exponent, err := strconv.Atoi(value[index+1:])
		if err != nil || exponent < -1024 || exponent > 1024 {
			return nil
		}
	}
	// Use decimal mantissas even when they have leading zeros.
	if !strings.ContainsAny(value, ".eE") {
		value += ".0"
	}
	number, _ := new(big.Rat).SetString(value)
	return number
}

func compareBools(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	default:
		return -1
	}
}

func comparisonMatches(operator string, compared int) bool {
	switch operator {
	case "eq", "in":
		return compared == 0
	case "neq":
		return compared != 0
	case "gt":
		return compared > 0
	case "gte":
		return compared >= 0
	case "lt":
		return compared < 0
	case "lte":
		return compared <= 0
	default:
		panic("unexpected comparison operator " + operator)
	}
}

type sortValue struct {
	kind   int
	text   string
	number *big.Rat
	flag   bool
}

func sortField(row row, field string) (sortValue, error) {
	value, err := comparisonValue(row.field(field))
	if err != nil {
		return sortValue{}, err
	}
	switch v := value.(type) {
	case nil:
		return sortValue{}, nil
	case bool:
		return sortValue{kind: 1, flag: v}, nil
	case json.Number:
		if number := parseNumber(string(v)); number != nil {
			return sortValue{kind: 2, number: number}, nil
		}
	case string:
		return sortValue{kind: 3, text: v}, nil
	}
	return sortValue{}, invalid("order field %q requires scalar values", field)
}

func (o ordering) compare(a, b sortValue) int {
	if a.kind == 0 || b.kind == 0 {
		difference := cmp.Compare(a.kind, b.kind)
		if o.nullsFirst {
			return difference
		}
		return -difference
	}
	result := cmp.Compare(a.kind, b.kind)
	if result == 0 {
		switch a.kind {
		case 1:
			result = compareBools(a.flag, b.flag)
		case 2:
			result = a.number.Cmp(b.number)
		case 3:
			result = strings.Compare(a.text, b.text)
		}
	}
	if o.descending {
		return -result
	}
	return result
}
