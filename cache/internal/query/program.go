package query

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"github.com/maypok86/otter/v2"
)

var filterPrograms = otter.Must(&otter.Options[string, *filterProgram]{MaximumSize: 256})

type filterProgram struct {
	program cel.Program
	leaves  map[string]filterLeaf
	// lower names the gt and gte leaves every selected row satisfies: those
	// joined to the root by and alone, without negation.
	lower []string
}

type filterLeaf struct {
	predicate
	// CEL propagates unknowns through negation and logical groups like SQL NULL.
	missing *types.Unknown
}

var comparisonOperators = map[string]string{
	"eq": "==", "neq": "!=", "gt": ">", "gte": ">=", "lt": "<", "lte": "<=",
}

func compileFilters(predicates []predicate) (*filterProgram, error) {
	filters := &filterProgram{leaves: make(map[string]filterLeaf)}
	var variables []cel.EnvOption
	source := filters.expression(predicate{op: "and", children: predicates}, &variables, true)
	env, err := cel.NewEnv(variables...)
	if err != nil {
		return nil, fmt.Errorf("create cache filter environment: %w", err)
	}
	ast, issues := env.Compile(source)
	if err := issues.Err(); err != nil {
		return nil, invalid("cannot compile cache filters: %v", err)
	}
	filters.program, err = env.Program(ast, cel.EvalOptions(cel.OptOptimize))
	if err != nil {
		return nil, fmt.Errorf("create cache filter program: %w", err)
	}
	return filters, nil
}

// expression compiles p; required reports that every selected row satisfies p.
func (f *filterProgram) expression(p predicate, variables *[]cel.EnvOption, required bool) string {
	required = required && !p.negate
	var expression string
	if p.children != nil {
		join := " && "
		if p.op == "or" {
			join = " || "
		}
		terms := make([]string, 0, len(p.children))
		for _, child := range p.children {
			terms = append(terms, f.expression(child, variables, required && p.op == "and"))
		}
		expression = "(" + strings.Join(terms, join) + ")"
	} else {
		name := "p" + strconv.Itoa(len(f.leaves))
		f.leaves[name] = filterLeaf{predicate: p, missing: types.NewUnknown(int64(len(f.leaves)), nil)}
		if required && (p.op == "gt" || p.op == "gte") {
			f.lower = append(f.lower, name)
		}
		expression = name
		kind := cel.BoolType
		if operator, ok := comparisonOperators[p.op]; ok {
			// Comparing an ordering result preserves exact decimals and uint64 values.
			kind = cel.IntType
			expression += " " + operator + " 0"
		}
		*variables = append(*variables, cel.Variable(name, kind))
	}
	if p.negate {
		return "!(" + expression + ")"
	}
	return expression
}

type filterActivation struct {
	filters    *filterProgram
	dateBounds map[string]time.Time
	row        row
	err        error
}

func (a *filterActivation) match(row row) (bool, error) {
	if a.filters == nil {
		return true, nil
	}
	a.row, a.err = row, nil
	out, _, err := a.filters.program.Eval(a)
	if a.err != nil {
		return false, a.err
	}
	return out == types.True, err
}

func (a *filterActivation) ResolveName(name string) (any, bool) {
	leaf, ok := a.filters.leaves[name]
	if !ok {
		return nil, false
	}
	value := a.row.field(leaf.field)
	var resolved ref.Val
	var err error
	if leaf.date != nil {
		resolved, err = leaf.resolveDate(value, a.dateBounds[name])
	} else if scalar, scalarErr := comparisonValue(value); scalarErr != nil {
		err = scalarErr
	} else {
		resolved, err = leaf.resolve(scalar)
	}
	if err == nil {
		return resolved, true
	}
	if a.err == nil {
		a.err = err
	}
	return types.WrapErr(err), true
}

func (a *filterActivation) Parent() cel.Activation { return nil }
