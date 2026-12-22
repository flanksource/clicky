// Package celscript lets a model run a CEL Script over the result of a
// read-only tool, and adds the celscript_help and celscript_eval tools.
//
// It is opt-in per surface, and off by default:
//
//	engine := celscript.New(celscript.Options{})
//	mcp.NewMcpServer(root).WithScripts(engine)
//	aichat.NewCobraToolProvider(aichat.CobraToolProviderOptions{Root: root, Scripts: engine})
//
// A list tool gives the script `rows`, an iterator over every matching row; any
// other tool gives it `result`. The package compiles gomplate's dependency
// tree, so only binaries that enable scripts should import it.
//
// Scripts run in strict mode: a misspelt field is an error, not a null that
// would quietly make a total wrong.
package celscript

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"cel.dev/cel-go/cel"
	"github.com/flanksource/clicky/rpc"
	commonsContext "github.com/flanksource/commons/context"
	"github.com/flanksource/gomplate/v4"
	"github.com/flanksource/gomplate/v4/celscript"
)

const (
	DefaultTimeout        = 30 * time.Second
	DefaultMaxOutputBytes = 64 << 10

	// programCacheTime is short because a model rarely sends the same script twice.
	programCacheTime = time.Minute
)

// Options configure an Engine.
type Options struct {
	// CelEnvs adds the host's CEL functions, per call.
	CelEnvs func(context.Context) []cel.EnvOption
	// Functions adds functions of type func() any, per call.
	Functions func(context.Context) map[string]any
	// Timeout bounds one script, including the pages it reads. Zero is DefaultTimeout.
	//
	// gomplate cannot cancel an evaluation: at the timeout the call fails and
	// rows stop, but a loop that reads no rows runs on until it finishes.
	Timeout time.Duration
	// MaxOutputBytes bounds a script's JSON result; a larger one is an error.
	// Zero is DefaultMaxOutputBytes.
	MaxOutputBytes int
}

// Engine runs CEL Scripts for tools.
type Engine struct{ options Options }

var _ rpc.ToolScriptEngine = (*Engine)(nil)

// New returns an engine for rpc.ToolScriptEngine options.
func New(options Options) *Engine {
	if options.Timeout <= 0 {
		options.Timeout = DefaultTimeout
	}
	if options.MaxOutputBytes <= 0 {
		options.MaxOutputBytes = DefaultMaxOutputBytes
	}
	return &Engine{options: options}
}

func (e *Engine) template(ctx context.Context, script string) gomplate.Template {
	template := gomplate.Template{Expression: script, Strict: true, CacheTime: programCacheTime}
	if e.options.CelEnvs != nil {
		template.CelEnvs = e.options.CelEnvs(ctx)
	}
	if e.options.Functions != nil {
		template.Functions = e.options.Functions(ctx)
	}
	return template
}

// Check reports a script's compile errors with their line and column.
func (e *Engine) Check(ctx context.Context, script string, variables ...string) error {
	_, err := e.compile(ctx, script, variables)
	return err
}

// compile checks script and returns the source to evaluate.
func (e *Engine) compile(ctx context.Context, script string, variables []string) (string, error) {
	environment := make(map[string]any, len(variables))
	for _, name := range variables {
		environment[name] = nil
	}
	env, err := cel.NewEnv(gomplate.CompileEnvOptions(environment, e.template(ctx, script))...)
	if err != nil {
		return "", fmt.Errorf("build the CEL environment: %w", err)
	}
	program, err := celscript.Transpile(script, variables)
	if err != nil {
		return "", err
	}
	if _, _, err := program.Compile(env); err != nil {
		return "", err
	}
	if !program.Lowered && strings.Contains(script, "\n") {
		// gomplate joins the lines of a plain expression, which would let a
		// comment swallow the rest of it. A return statement keeps its lines.
		return "return (" + script + "\n)", nil
	}
	return script, nil
}

// Run evaluates script and returns its value as JSON.
func (e *Engine) Run(ctx context.Context, script string, variables map[string]any) (json.RawMessage, error) {
	value, err := e.evaluate(ctx, script, variables)
	if err != nil {
		return nil, err
	}
	return e.encode(value)
}

type outcome struct {
	value any
	err   error
}

func (e *Engine) evaluate(ctx context.Context, script string, variables map[string]any) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, e.options.Timeout)
	defer cancel()

	environment := make(map[string]any, len(variables))
	var streams []*stream
	defer func() {
		// Rows the evaluation never took over, because it did not start.
		for _, s := range streams {
			_ = s.rows.Close()
		}
	}()
	for name, value := range variables {
		if rows, ok := value.(rpc.ScriptRows); ok {
			s := &stream{ctx: ctx, rows: rows}
			streams = append(streams, s)
			environment[name] = s
			continue
		}
		wire, err := wireValue(value)
		if err != nil {
			return nil, err
		}
		environment[name] = wire
	}
	source, err := e.compile(ctx, script, slices.Sorted(maps.Keys(environment)))
	if err != nil {
		return nil, err
	}

	done := make(chan outcome, 1)
	owned := streams
	streams = nil
	go func() {
		done <- e.runOwned(ctx, source, environment, owned)
	}()
	select {
	case finished := <-done:
		return finished.value, finished.err
	case <-ctx.Done():
		return nil, e.stopped(ctx)
	}
}

func (e *Engine) stopped(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("the script ran for longer than %s: narrow the tool's filters or read fewer rows", e.options.Timeout)
	}
	return ctx.Err()
}

// runOwned evaluates on its own goroutine, so it owns the rows and turns a
// panic in a CEL function into an error.
func (e *Engine) runOwned(ctx context.Context, source string, environment map[string]any, streams []*stream) (out outcome) {
	defer func() {
		if recovered := recover(); recovered != nil {
			out = outcome{err: fmt.Errorf("the script panicked: %v", recovered)}
		}
		for _, s := range streams {
			if err := s.finish(); err != nil {
				out = outcome{err: err}
			}
		}
		if ctx.Err() != nil {
			out = outcome{err: e.stopped(ctx)}
		}
	}()
	value, err := gomplate.RunExpressionContext(commonsContext.NewContext(ctx), environment, e.template(ctx, source))
	return outcome{value: value, err: err}
}

func (e *Engine) encode(value any) (json.RawMessage, error) {
	encoded, err := json.Marshal(jsonValue(value))
	if err != nil {
		return nil, fmt.Errorf("the script's result is not JSON: %w", err)
	}
	if len(encoded) > e.options.MaxOutputBytes {
		return nil, fmt.Errorf("the script returned %d bytes, more than the %d allowed: return a total, fewer fields or fewer rows", len(encoded), e.options.MaxOutputBytes)
	}
	return encoded, nil
}
