package celscript

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"cel.dev/cel-go/common/types"
	"github.com/flanksource/clicky/entity"
	"github.com/flanksource/gomplate/v4/celvalues"
)

var adapter = celvalues.NewAdapter(types.DefaultTypeAdapter)

// wireValue converts a tool's Go value to the shape its JSON output has, so a
// script reads the fields the tool's schema documents, including those a type
// writes itself with MarshalJSON.
//
// JSON has one number type and CEL does not add an int to a double, so each
// number takes the type of the Go field it came from: a float field holding 5
// is a double in every row. A number with no Go field behind it is a double.
func wireValue(value any) (any, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode the tool's result: %w", err)
	}
	decoded, err := decodeJSON(encoded)
	if err != nil {
		return nil, fmt.Errorf("decode the tool's result: %w", err)
	}
	return typed(decoded, reflect.ValueOf(value))
}

func decodeJSON(encoded []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return nil, err
	}
	return decoded, nil
}

func typed(decoded any, host reflect.Value) (any, error) {
	host = concrete(host)
	var err error
	switch value := decoded.(type) {
	case map[string]any:
		for key, element := range value {
			if value[key], err = typed(element, hostField(host, key)); err != nil {
				return nil, err
			}
		}
	case []any:
		for i, element := range value {
			var item reflect.Value
			if (host.Kind() == reflect.Slice || host.Kind() == reflect.Array) && i < host.Len() {
				item = host.Index(i)
			}
			if value[i], err = typed(element, item); err != nil {
				return nil, err
			}
		}
	case json.Number:
		if host.Type() == reflect.TypeFor[json.Number]() {
			return literalNumber(value)
		}
		if host.CanInt() || host.CanUint() {
			if number, err := value.Int64(); err == nil {
				return number, nil
			}
		}
		return value.Float64()
	}
	return decoded, nil
}

// concrete follows pointers, interfaces and an entity row's wrapper to the value
// that was encoded. A value that is absent stays invalid.
func concrete(host reflect.Value) reflect.Value {
	for host.IsValid() {
		if host.CanInterface() {
			if inner := entity.UnwrapRow(host.Interface()); reflect.TypeOf(inner) != nil && host.Kind() == reflect.Struct && reflect.TypeOf(inner) != host.Type() {
				host = reflect.ValueOf(inner)
				continue
			}
		}
		if host.Kind() != reflect.Pointer && host.Kind() != reflect.Interface {
			return host
		}
		host = host.Elem()
	}
	return reflect.ValueOf(struct{}{})
}

func hostField(host reflect.Value, key string) reflect.Value {
	switch host.Kind() {
	case reflect.Struct:
		if field, ok := celvalues.Field(host, key); ok {
			return field
		}
	case reflect.Map:
		if host.Type().Key().Kind() == reflect.String {
			return host.MapIndex(reflect.ValueOf(key).Convert(host.Type().Key()))
		}
	}
	return reflect.Value{}
}

// literalNumber types a number by how it is written: 5 is an int, 5.0 a double.
func literalNumber(number json.Number) (any, error) {
	if whole, err := number.Int64(); err == nil {
		return whole, nil
	}
	return number.Float64()
}

// literalNumbers types every number of decoded JSON that has no Go value behind it.
func literalNumbers(decoded any) (any, error) {
	var err error
	switch value := decoded.(type) {
	case map[string]any:
		for key, element := range value {
			if value[key], err = literalNumbers(element); err != nil {
				return nil, err
			}
		}
	case []any:
		for i, element := range value {
			if value[i], err = literalNumbers(element); err != nil {
				return nil, err
			}
		}
	case json.Number:
		return literalNumber(value)
	}
	return decoded, nil
}

// jsonValue makes a script's result encodable: map keys become text, as a script
// may group by a number, and durations read as CEL writes them.
func jsonValue(value any) any {
	switch typed := value.(type) {
	case map[any]any:
		out := make(map[string]any, len(typed))
		for key, element := range typed {
			out[fmt.Sprint(key)] = jsonValue(element)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, element := range typed {
			out[key] = jsonValue(element)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, element := range typed {
			out[i] = jsonValue(element)
		}
		return out
	case time.Duration:
		return typed.String()
	}
	return value
}

// typeName names a result the way CEL does.
func typeName(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case bool:
		return "bool"
	case string:
		return "string"
	case int64:
		return "int"
	case uint64:
		return "uint"
	case float64:
		return "double"
	case []byte:
		return "bytes"
	case time.Time:
		return "timestamp"
	case time.Duration:
		return "duration"
	}
	switch reflect.ValueOf(value).Kind() {
	case reflect.Slice, reflect.Array:
		return "list"
	case reflect.Map:
		return "map"
	}
	return fmt.Sprintf("%T", value)
}
