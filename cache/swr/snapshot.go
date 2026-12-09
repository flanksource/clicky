package swr

import "reflect"

type snapshotVisit struct {
	typ     reflect.Type
	address uintptr
	length  int
}

// Snapshot types with private mutable state can implement Clone() T. Ordinary
// JSON-shaped values are detached by copying their exported fields recursively.
func cloneSnapshot[T any](data T) T {
	value := reflect.ValueOf(data)
	if !value.IsValid() || (value.Kind() == reflect.Pointer && value.IsNil()) {
		return data
	}
	if clone, ok := any(data).(interface{ Clone() T }); ok {
		return clone.Clone()
	}
	return cloneValue(value, make(map[snapshotVisit]reflect.Value)).Interface().(T)
}

func cloneValue(value reflect.Value, seen map[snapshotVisit]reflect.Value) reflect.Value {
	switch value.Kind() {
	case reflect.Interface:
		if !value.IsNil() {
			return cloneValue(value.Elem(), seen)
		}
	case reflect.Array, reflect.Struct:
		return cloneAggregate(value, seen)
	case reflect.Map, reflect.Pointer, reflect.Slice:
		if !value.IsNil() {
			return cloneReference(value, seen)
		}
	}
	return value
}

func cloneAggregate(value reflect.Value, seen map[snapshotVisit]reflect.Value) reflect.Value {
	var copied reflect.Value
	if value.Kind() == reflect.Struct {
		for i := range value.NumField() {
			if value.Type().Field(i).IsExported() {
				field := value.Field(i)
				cloned := cloneValue(field, seen)
				if cloned != field {
					if !copied.IsValid() {
						copied = reflect.New(value.Type()).Elem()
						copied.Set(value)
					}
					copied.Field(i).Set(cloned)
				}
			}
		}
	} else {
		for i := range value.Len() {
			item := value.Index(i)
			cloned := cloneValue(item, seen)
			if cloned != item {
				if !copied.IsValid() {
					copied = reflect.New(value.Type()).Elem()
					copied.Set(value)
				}
				copied.Index(i).Set(cloned)
			}
		}
	}
	if copied.IsValid() {
		return copied
	}
	return value
}

func cloneReference(value reflect.Value, seen map[snapshotVisit]reflect.Value) reflect.Value {
	visit := snapshotVisit{typ: value.Type(), address: value.Pointer()}
	if value.Kind() == reflect.Slice {
		visit.length = value.Len()
	}
	if copied := seen[visit]; copied.IsValid() {
		return copied
	}
	switch value.Kind() {
	case reflect.Map:
		copied := reflect.MakeMapWithSize(value.Type(), value.Len())
		seen[visit] = copied
		for key, item := range value.Seq2() {
			copied.SetMapIndex(cloneValue(key, seen), cloneValue(item, seen))
		}
		return copied
	case reflect.Slice:
		copied := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
		seen[visit] = copied
		for i := range value.Len() {
			copied.Index(i).Set(cloneValue(value.Index(i), seen))
		}
		return copied
	default:
		copied := reflect.New(value.Type().Elem()).Convert(value.Type())
		seen[visit] = copied
		copied.Elem().Set(cloneValue(value.Elem(), seen))
		return copied
	}
}
