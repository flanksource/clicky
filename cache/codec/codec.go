// Package codec provides serialization and byte filters for cache values.
package codec

import "encoding/json"

// Filter transforms serialized values and reverses the transform on reads.
// A filter must be safe for concurrent use and must leave its input intact.
type Filter interface {
	Encode([]byte) ([]byte, error)
	Decode([]byte) ([]byte, error)
}

// JSON serializes values using the standard JSON marshaling rules.
type JSON[T any] struct {
	Filter Filter
}

func (j JSON[T]) Encode(value T) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil || j.Filter == nil {
		return raw, err
	}
	return j.Filter.Encode(raw)
}

func (j JSON[T]) Decode(raw []byte) (T, error) {
	var value T
	if j.Filter != nil {
		var err error
		raw, err = j.Filter.Decode(raw)
		if err != nil {
			return value, err
		}
	}
	err := json.Unmarshal(raw, &value)
	return value, err
}
