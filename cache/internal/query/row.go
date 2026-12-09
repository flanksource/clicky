package query

import (
	"bytes"
	"encoding"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
)

type row struct {
	original any
	decoded  map[string]any
	value    reflect.Value
	columns  map[string]structColumn
}

type structColumn struct {
	index     int
	omitEmpty bool
	omitZero  bool
}

type rowPlan struct {
	direct  bool
	columns map[string]structColumn
}

var (
	jsonMarshaler = reflect.TypeFor[json.Marshaler]()
	textMarshaler = reflect.TypeFor[encoding.TextMarshaler]()
	zeroChecker   = reflect.TypeFor[interface{ IsZero() bool }]()
)

func readRow(value any, plans map[reflect.Type]rowPlan) (row, error) {
	switch v := value.(type) {
	case json.RawMessage:
		if !json.Valid(v) {
			return row{}, fmt.Errorf("cache row contains invalid JSON")
		}
		return decodeRow(v)
	case map[string]any:
		if v != nil {
			return row{original: v, decoded: v}, nil
		}
	}
	valueType := reflect.TypeOf(value)
	if valueType == nil {
		return row{}, fmt.Errorf("cache row must be a JSON object")
	}
	plan, ok := plans[valueType]
	if !ok {
		plan = planRow(valueType)
		plans[valueType] = plan
	}
	if plan.direct {
		v := reflect.Indirect(reflect.ValueOf(value))
		for v.Kind() == reflect.Pointer {
			v = v.Elem()
		}
		if v.IsValid() && (v.Kind() != reflect.Map || !v.IsNil()) {
			return row{original: value, value: v, columns: plan.columns}, nil
		}
		return row{}, fmt.Errorf("cache row must be a JSON object")
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return row{}, err
	}
	return decodeRow(raw)
}

func planRow(t reflect.Type) rowPlan {
	for {
		if marshals(t) {
			return rowPlan{}
		}
		if t.Kind() != reflect.Pointer {
			break
		}
		t = t.Elem()
	}
	if t.Kind() == reflect.Map && t.Key().Kind() == reflect.String {
		return rowPlan{direct: true}
	}
	if t.Kind() != reflect.Struct {
		return rowPlan{}
	}
	columns := make(map[string]structColumn, t.NumField())
	for i := range t.NumField() {
		field := t.Field(i)
		tag := field.Tag.Get("json")
		if tag == "-" || (!field.IsExported() && !field.Anonymous) {
			continue
		}
		name, options, _ := strings.Cut(tag, ",")
		if name != "" && !fieldName.MatchString(name) {
			return rowPlan{}
		}
		if name == "" {
			name = field.Name
		}
		column := structColumn{index: i}
		for option := range strings.SplitSeq(options, ",") {
			switch option {
			case "string":
				return rowPlan{}
			case "omitempty":
				column.omitEmpty = true
			case "omitzero":
				column.omitZero = true
			}
		}
		if _, duplicate := columns[name]; duplicate || field.Anonymous ||
			(column.omitZero && (field.Type.Implements(zeroChecker) || reflect.PointerTo(field.Type).Implements(zeroChecker))) {
			return rowPlan{}
		}
		columns[name] = column
	}
	return rowPlan{direct: true, columns: columns}
}

func decodeRow(raw []byte) (row, error) {
	var fields map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&fields); err != nil || fields == nil {
		return row{}, fmt.Errorf("cache row must be a JSON object")
	}
	return row{original: fields, decoded: fields}, nil
}

func (r row) field(name string) any {
	if r.decoded != nil {
		return r.decoded[name]
	}
	if r.value.Kind() == reflect.Map {
		value := r.value.MapIndex(reflect.ValueOf(name).Convert(r.value.Type().Key()))
		if value.IsValid() {
			return value.Interface()
		}
		return nil
	}
	column, ok := r.columns[name]
	if !ok {
		return nil
	}
	value := r.value.Field(column.index)
	if (column.omitEmpty && emptyJSONField(value)) || (column.omitZero && value.IsZero()) {
		return nil
	}
	if value.CanAddr() && !marshals(value.Type()) && marshals(value.Addr().Type()) {
		return value.Addr().Interface()
	}
	return value.Interface()
}

func emptyJSONField(value reflect.Value) bool {
	switch value.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return value.Len() == 0
	case reflect.Struct:
		return false
	default:
		return value.IsZero()
	}
}

func marshals(t reflect.Type) bool {
	return t.Implements(jsonMarshaler) || t.Implements(textMarshaler)
}

func comparisonValue(value any) (any, error) {
	switch value.(type) {
	case nil, string, bool, json.Number:
		return value, nil
	}
	v := reflect.ValueOf(value)
	for {
		if (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) && v.IsNil() {
			return nil, nil
		}
		if marshals(v.Type()) {
			return decodeField(v.Interface())
		}
		if v.Kind() != reflect.Pointer && v.Kind() != reflect.Interface {
			break
		}
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.String:
		return v.String(), nil
	case reflect.Bool:
		return v.Bool(), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return json.Number(strconv.FormatInt(v.Int(), 10)), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return json.Number(strconv.FormatUint(v.Uint(), 10)), nil
	case reflect.Float32, reflect.Float64:
		if n := v.Float(); !math.IsInf(n, 0) && !math.IsNaN(n) {
			return json.Number(strconv.FormatFloat(n, 'g', -1, v.Type().Bits())), nil
		}
		return nil, fmt.Errorf("cache row has a non-finite number")
	case reflect.Map, reflect.Slice:
		if v.IsNil() {
			return nil, nil
		}
		if v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Uint8 {
			return decodeField(v.Interface())
		}
	}
	return value, nil
}

func decodeField(value any) (any, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var result any
	err = decoder.Decode(&result)
	return result, err
}
