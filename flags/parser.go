package flags

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/flanksource/commons/duration"
)

// ParseStructFields recursively parses struct fields including embedded structs
// and returns a flat list of all fields with flag tags
func ParseStructFields(structType reflect.Type) ([]FieldInfo, error) {
	if structType.Kind() != reflect.Struct {
		return nil, fmt.Errorf("expected struct type, got %s", structType.Kind())
	}

	var fields []FieldInfo
	err := parseStructFieldsRecursive(structType, nil, &fields)
	return fields, err
}

// parseStructFieldsRecursive recursively processes struct fields
// fieldPath tracks the indices needed to navigate from root to current field
func parseStructFieldsRecursive(structType reflect.Type, fieldPath []int, fields *[]FieldInfo) error {
	for i := 0; i < structType.NumField(); i++ {
		field := structType.Field(i)
		currentPath := append([]int{}, fieldPath...)
		currentPath = append(currentPath, i)

		// Handle embedded/anonymous struct fields
		if field.Anonymous {
			fieldType := field.Type
			// Dereference pointer if needed
			if fieldType.Kind() == reflect.Pointer {
				fieldType = fieldType.Elem()
			}

			if fieldType.Kind() == reflect.Struct {
				// Recursively process embedded struct
				if err := parseStructFieldsRecursive(fieldType, currentPath, fields); err != nil {
					return err
				}
				continue
			}
		}

		// Check for flag tag on this field. The flag tag may carry a
		// comma-delimited shorthand, e.g. `flag:"limit,l"` → --limit | -l.
		flagName, commaShort := splitFlagTag(field.Tag.Get("flag"))
		isArgs := field.Tag.Get("args") == "true"
		isStdin := field.Tag.Get("stdin") == "true"

		// Skip fields that don't have flag, args, or stdin tags
		if (flagName == "" || flagName == "-") && !isArgs && !isStdin {
			continue
		}

		// An explicit short tag takes precedence over the comma-derived alias.
		shortFlag := field.Tag.Get("short")
		if shortFlag == "" {
			shortFlag = commaShort
		}
		if l := len([]rune(shortFlag)); l > 1 {
			return fmt.Errorf("field %s: flag shorthand %q must be a single character", field.Name, shortFlag)
		}

		// Extract flag metadata
		cliFileRead, rpcFileRead := parseFileReadTag(field.Tag.Get("clicky"))
		literalSlice := false
		if raw := field.Tag.Get("split"); raw != "" {
			split, err := strconv.ParseBool(raw)
			if err != nil {
				return fmt.Errorf("field %s: invalid split tag %q", field.Name, raw)
			}
			if field.Type.Kind() != reflect.Slice || field.Type.Elem().Kind() != reflect.String {
				return fmt.Errorf("field %s: split applies only to []string fields", field.Name)
			}
			literalSlice = !split
		}
		info := FieldInfo{
			FieldName:    field.Name,
			FieldPath:    currentPath,
			FieldType:    field.Type,
			FlagName:     flagName,
			Help:         field.Tag.Get("help"),
			Category:     field.Tag.Get("category"),
			DefaultValue: field.Tag.Get("default"),
			ShortFlag:    shortFlag,
			Required:     field.Tag.Get("required") == "true",
			Hidden:       field.Tag.Get("hidden") == "true",
			IsStdin:      isStdin,
			IsArgs:       isArgs,
			LiteralSlice: literalSlice,
			CLIFileRead:  cliFileRead,
			RPCFileRead:  rpcFileRead,
			Enum:         splitEnumTag(field.Tag.Get("enum")),
			FileInput:    field.Tag.Get("file") == "true",
		}
		if err := validateFileInput(info); err != nil {
			return fmt.Errorf("field %s: %w", field.Name, err)
		}
		if err := validateDefault(info); err != nil {
			return fmt.Errorf("field %s: invalid default %q: %w", field.Name, info.DefaultValue, err)
		}

		*fields = append(*fields, info)
	}

	return nil
}

// validateFileInput refuses a `file:"true"` tag on a field that cannot name
// files: a flag names one file (string), the args field one or more.
func validateFileInput(info FieldInfo) error {
	if !info.FileInput {
		return nil
	}
	kind := info.FieldType.Kind()
	stringSlice := kind == reflect.Slice && info.FieldType.Elem().Kind() == reflect.String
	switch {
	case info.IsArgs && (kind == reflect.String || stringSlice):
		if info.FlagName != "" && info.FlagName != "-" {
			return fmt.Errorf("file tag on an args field that is also --%s: tag the flag or the args, not both", info.FlagName)
		}
		return nil
	case !info.IsArgs && kind == reflect.String && info.FlagName != "" && info.FlagName != "-":
		return nil
	}
	return fmt.Errorf("file tag needs a string flag or a string/[]string args field, not %s", info.FieldType)
}

// validateDefault parses a `default:` tag the way BindFlag will, so a tag the
// field type cannot hold fails at registration instead of binding a zero value.
func validateDefault(info FieldInfo) error {
	if info.DefaultValue == "" {
		return nil
	}
	var err error
	if info.FieldType == reflect.TypeOf((*bool)(nil)) {
		_, err = strconv.ParseBool(info.DefaultValue)
		return err
	}
	if info.FieldType.String() == "time.Time" {
		_, err = parseTime(info.DefaultValue)
		return err
	}
	switch info.FieldType.Kind() {
	case reflect.Int64:
		if info.FieldType.String() == "time.Duration" {
			_, err = time.ParseDuration(info.DefaultValue)
		} else if info.FieldType.String() == "duration.Duration" {
			_, err = duration.ParseDuration(info.DefaultValue)
		} else {
			_, err = strconv.ParseInt(info.DefaultValue, 10, 64)
		}
	case reflect.Struct, reflect.Map, reflect.Pointer, reflect.Array, reflect.Slice:
		if isJSONField(info.FieldType) {
			_, err = parseJSONFlag(info.FieldType, info.DefaultValue)
		}
	case reflect.Int:
		_, err = strconv.Atoi(info.DefaultValue)
	case reflect.Float64:
		_, err = strconv.ParseFloat(info.DefaultValue, 64)
	case reflect.Bool:
		_, err = strconv.ParseBool(info.DefaultValue)
	default:
		switch info.FieldType.String() {
		case "duration.Duration":
			_, err = duration.ParseDuration(info.DefaultValue)
		case "time.Time":
			_, err = parseTime(info.DefaultValue)
		}
	}
	return err
}

// splitEnumTag splits an `enum:"a,b,c"` tag into its values, trimming space and
// dropping empties so a trailing comma is not a third, blank choice. An absent
// tag yields nil — the field simply has no closed set.
func splitEnumTag(tag string) []string {
	if strings.TrimSpace(tag) == "" {
		return nil
	}
	var values []string
	for _, part := range strings.Split(tag, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			values = append(values, trimmed)
		}
	}
	return values
}

// parseFileReadTag reads the `@file` opt-in tokens out of a clicky:"..." tag.
//
// The tag is shared with the schema vocabulary in rpc/openapi_reflect.go, which
// is comma-separated; whitespace is accepted as a separator too so
// `clicky:"cli-file-read rpc-file-read"` reads naturally. Tokens this package
// does not recognise are left alone — they belong to the schema side.
func parseFileReadTag(tag string) (cli, rpc bool) {
	for _, part := range strings.FieldsFunc(tag, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t'
	}) {
		switch strings.TrimSpace(part) {
		case "cli-file-read":
			cli = true
		case "rpc-file-read":
			rpc = true
		}
	}
	return cli, rpc
}

// splitFlagTag splits a flag tag into its long name and optional single-char
// shorthand, e.g. "limit,l" → ("limit", "l"). Whitespace around each part is
// trimmed. A tag with no comma yields an empty shorthand.
func splitFlagTag(tag string) (name, short string) {
	long, rest, found := strings.Cut(tag, ",")
	if !found {
		return strings.TrimSpace(long), ""
	}
	return strings.TrimSpace(long), strings.TrimSpace(rest)
}

// GetFieldByPath navigates through embedded structs using field indices
func GetFieldByPath(structValue reflect.Value, fieldPath []int) reflect.Value {
	current := structValue
	for position, index := range fieldPath {
		current = current.Field(index)

		// If we hit an embedded pointer struct, dereference it
		if current.Kind() == reflect.Pointer && position < len(fieldPath)-1 {
			if current.IsNil() {
				// Initialize nil embedded struct pointer
				current.Set(reflect.New(current.Type().Elem()))
			}
			current = current.Elem()
		}
	}
	return current
}
