// Package gomplatefilter adds CEL Script and gomplate functions to
// filter expressions. It compiles gomplate's Kubernetes dependency tree, so
// only binaries that need those functions should import it.
package gomplatefilter

import (
	"fmt"
	"maps"
	"slices"

	"cel.dev/cel-go/cel"
	"github.com/flanksource/clicky/api/filter"
	"github.com/flanksource/clicky/api/filter/celfilter"
	"github.com/flanksource/gomplate/v4"
	"github.com/flanksource/gomplate/v4/celscript"
)

// EnvOptions returns the gomplate CEL functions for other CEL environments.
func EnvOptions() []cel.EnvOption {
	return gomplate.GetCelEnv(map[string]any{})
}

// Use enables CEL expressions and CEL Script with gomplate functions.
func Use() {
	filter.SetAdapter(adapter{cel: celfilter.New(EnvOptions()...)})
}

type adapter struct {
	cel *celfilter.Adapter
}

func (a adapter) Validate(expression string) error {
	script, err := celscript.Transpile(expression, nil)
	if err != nil {
		return err
	}
	env, err := a.cel.Environment(nil)
	if err != nil {
		return err
	}
	_, issues := env.Parse(script.CEL)
	return script.MapIssues(issues)
}

func (a adapter) Compile(expression string, sample map[string]any) (filter.Predicate, error) {
	script, err := celscript.Transpile(expression, slices.Collect(maps.Keys(sample)))
	if err != nil {
		return nil, err
	}
	env, err := a.cel.Environment(sample)
	if err != nil {
		return nil, err
	}
	env, ast, err := script.Compile(env)
	if err != nil {
		return nil, fmt.Errorf("compile CEL expression %q: %w", expression, err)
	}
	return celfilter.NewPredicate(env, ast, expression)
}
