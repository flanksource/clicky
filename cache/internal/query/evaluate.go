package query

import (
	"cmp"
	"encoding/json"
	"math/big"
	"strconv"
	"strings"

	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
)

func (p filterLeaf) resolve(value any) (ref.Val, error) {
	if p.op == "is" {
		switch p.args[0].text {
		case "null", "unknown":
			return types.Bool(value == nil), nil
		case "not_null":
			return types.Bool(value != nil), nil
		default:
			return types.Bool(value == (p.args[0].text == "true")), nil
		}
	}
	if value == nil {
		return p.missing, nil
	}
	if p.match != nil {
		text, ok := value.(string)
		if !ok {
			return nil, invalid("%s requires a text field, got %q", p.op, p.field)
		}
		return types.Bool(p.match(text)), nil
	}
	for _, arg := range p.args {
		compared, ok := arg.compare(value)
		if !ok {
			return nil, invalid("invalid %s operand %q for field %q", p.op, arg.text, p.field)
		}
		if p.op != "in" {
			return types.Int(compared), nil
		}
		if compared == 0 {
			return types.True, nil
		}
	}
	return types.False, nil
}

func (arg operand) compare(value any) (int, bool) {
	switch v := value.(type) {
	case string:
		// Timestamps compare as instants, whatever their zone or precision.
		if stamp, ok := parseTimestamp(v); ok {
			if bound, ok := parseTimestamp(arg.text); ok {
				return stamp.Compare(bound), true
			}
		}
		return strings.Compare(v, arg.text), true
	case bool:
		if arg.text == "true" || arg.text == "false" {
			return compareBools(v, arg.text == "true"), true
		}
	case int64:
		if arg.number != nil && arg.number.IsInt() && arg.number.Num().IsInt64() {
			return cmp.Compare(v, arg.number.Num().Int64()), true
		}
	case uint64:
		if arg.number != nil && arg.number.IsInt() && arg.number.Num().IsUint64() {
			return cmp.Compare(v, arg.number.Num().Uint64()), true
		}
	}
	if arg.number != nil {
		if n := numberValue(value); n != nil {
			return n.Cmp(arg.number), true
		}
	}
	return 0, false
}

func numberValue(value any) *big.Rat {
	switch v := value.(type) {
	case int64:
		return new(big.Rat).SetInt64(v)
	case uint64:
		return new(big.Rat).SetUint64(v)
	case json.Number:
		return parseNumber(string(v))
	default:
		return nil
	}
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
	case string:
		return sortValue{kind: 3, text: v}, nil
	}
	if number := numberValue(value); number != nil {
		return sortValue{kind: 2, number: number}, nil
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
