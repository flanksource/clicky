package celscript

import (
	"context"
	"errors"
	"reflect"

	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
	"github.com/flanksource/clicky/rpc"
)

var (
	errSecondPass = errors.New("rows can be read only once: use one for loop, or keep what you need first with let kept = rows.map(r, r.field)")
	errNotAValue  = errors.New("rows is an iterator, not a list: use a for loop, or rows.map(r, r.field) or rows.filter(r, condition) to get a list")

	streamType = types.NewOpaqueType("rows").WithTraits(traits.IterableType)
)

// stream is the `rows` of a script: iterable and nothing else, so an expression
// that needs a size or an index fails instead of reading everything into memory.
//
// cel-go ignores an element's error when a macro's body never reads the
// element, so a failure is kept in err, which outranks the script's value.
type stream struct {
	ctx     context.Context
	rows    rpc.ScriptRows
	started bool
	err     error
}

func (s *stream) Iterator() traits.Iterator {
	if s.started {
		s.fail(errSecondPass)
	}
	s.started = true
	return &streamIterator{stream: s}
}

func (s *stream) fail(err error) {
	if s.err == nil {
		s.err = err
	}
}

// finish closes the rows and returns what went wrong while reading them.
func (s *stream) finish() error {
	if err := s.rows.Close(); err != nil {
		s.fail(err)
	}
	return s.err
}

func (s *stream) ConvertToNative(reflect.Type) (any, error) { return nil, errNotAValue }
func (s *stream) ConvertToType(target ref.Type) ref.Val {
	if target == types.TypeType {
		return streamType
	}
	return types.WrapErr(errNotAValue)
}
func (s *stream) Equal(ref.Val) ref.Val        { return types.WrapErr(errNotAValue) }
func (s *stream) Type() ref.Type               { return streamType }
func (s *stream) Value() any                   { return s }
func (s *stream) MarshalJSON() ([]byte, error) { return nil, errNotAValue }

type streamIterator struct {
	*stream
	next ref.Val
}

func (i *streamIterator) HasNext() ref.Val {
	if i.err != nil {
		return types.False
	}
	if i.next != nil {
		return types.True
	}
	if err := i.ctx.Err(); err != nil {
		i.fail(err)
		return types.False
	}
	if !i.rows.Next() {
		if err := i.rows.Err(); err != nil {
			i.fail(err)
		}
		return types.False
	}
	row, err := wireValue(i.rows.Row())
	if err != nil {
		i.fail(err)
		return types.False
	}
	i.next = adapter.NativeToValue(row)
	return types.True
}

func (i *streamIterator) Next() ref.Val {
	if i.HasNext() != types.True {
		return types.WrapErr(errors.New("rows has no more elements"))
	}
	row := i.next
	i.next = nil
	return row
}
