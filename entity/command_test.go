package entity

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/flanksource/clicky/api"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// prettyErr is a test error that carries a clicky rendering interface —
// the shape renderableError must detect so the command runner renders it
// through the format pipeline instead of collapsing it to Error().
type prettyErr struct{ msg string }

func (e *prettyErr) Error() string    { return e.msg }
func (e *prettyErr) Pretty() api.Text { return api.Text{Content: "rendered: " + e.msg} }

func TestRenderableError_DetectsErrorImplementingPretty(t *testing.T) {
	rich, ok := renderableError(&prettyErr{msg: "boom"})
	if !ok {
		t.Fatalf("renderableError must detect an error implementing Pretty()")
	}
	if api.TryTypedValue(rich) == nil {
		t.Fatalf("the returned value must be renderable by the format pipeline")
	}
}

func TestRenderableError_WalksWrappedChain(t *testing.T) {
	// A fmt-wrapped rich error must still be detected — clicky walks the
	// Unwrap chain so a renderable cause survives an outer fmt.Errorf.
	wrapped := fmt.Errorf("dispatching: %w", &prettyErr{msg: "boom"})
	rich, ok := renderableError(wrapped)
	if !ok {
		t.Fatalf("renderableError must walk the Unwrap chain to find a renderable cause")
	}
	if _, isPretty := rich.(*prettyErr); !isPretty {
		t.Fatalf("renderableError must return the matched *prettyErr, got %T", rich)
	}
}

func TestRenderableError_WalksJoinedErrors(t *testing.T) {
	// A command that fails with a partial result joins the error with the
	// result's render error — errors.Join(err, nil) when that render succeeds.
	// A joined error has no single Unwrap, so the rich cause must still be found.
	for name, joined := range map[string]error{
		"joined with a nil render error": errors.Join(&prettyErr{msg: "boom"}, nil),
		"after a plain error":            errors.Join(errors.New("render failed"), &prettyErr{msg: "boom"}),
		"wrapped inside a join":          errors.Join(fmt.Errorf("dispatching: %w", &prettyErr{msg: "boom"})),
	} {
		t.Run(name, func(t *testing.T) {
			rich, ok := renderableError(joined)
			require.True(t, ok, "renderableError must walk every error of a join")
			assert.IsType(t, &prettyErr{}, rich)
		})
	}
}

func TestRenderableError_PlainErrorIsNotRenderable(t *testing.T) {
	// A plain error carries no rendering interface — the command runner
	// must fall back to logging Error(), not the render pipeline.
	if _, ok := renderableError(errors.New("plain failure")); ok {
		t.Fatalf("a plain error must not be reported as renderable")
	}
}

// The positional <id> names the record an update acts on; a body field must
// not silently retarget the call to a different record.
func TestUpdatePositionalIDIsAuthoritative(t *testing.T) {
	previous := ParseArgs
	t.Cleanup(func() { ParseArgs = previous })
	ParseArgs = func(args []string) (map[string]any, error) {
		parsed := map[string]any{}
		for _, arg := range args {
			key, value, _ := strings.Cut(arg, "=")
			parsed[key] = value
		}
		return parsed, nil
	}

	var received map[string]string
	parent := &cobra.Command{Use: "todos"}
	generateBodyCommand(parent, "update", "Update a todo", EntityOperation{
		Verb: "update",
		DataFunc: func(flagMap map[string]string, _ []string) (any, error) {
			received = flagMap
			return nil, nil
		},
	})
	update, _, err := parent.Find([]string{"update"})
	require.NoError(t, err)

	err = update.RunE(update, []string{"todo-1", "id=todo-2"})
	require.ErrorContains(t, err, "todo-2")
	assert.Nil(t, received, "a conflicting id must be rejected before the update runs")

	require.NoError(t, update.RunE(update, []string{"todo-1", "id=todo-1", "status=done"}))
	assert.Equal(t, map[string]string{"id": "todo-1", "status": "done"}, received)
}
