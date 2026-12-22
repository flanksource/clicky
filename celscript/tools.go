package celscript

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/flanksource/clicky/entity"
	"github.com/flanksource/clicky/rpc"
	"github.com/flanksource/gomplate/v4"
	"github.com/flanksource/gomplate/v4/catalog"
	"github.com/flanksource/gomplate/v4/genmonarch"
)

const (
	helpTool = "celscript_help"
	evalTool = "celscript_eval"

	guidePath = "docs/content/cel-script.md"
	// maxHelpFunctions bounds how many functions one answer describes.
	maxHelpFunctions = 40
)

const toolGuide = `# CEL Script in tools

- A list tool gives the script ` + "`rows`" + `, an iterator over every matching row. It is read once and has no size or index. Count and total in one loop:
  ` + "`let n = 0; let total = 0.0; for r in rows { n += 1; total += r.amount }; return {\"n\": n, \"total\": total}`" + `
- ` + "`rows.map(r, r.name)` and `rows.filter(r, r.amount > 100.0)`" + ` return lists. Any other tool gives the script ` + "`result`" + `.
- Fields have the names of the tool's JSON output. An unknown field is an error; read one that can be absent with ` + "`r.?field.orValue(0.0)`" + `.
- An int and a double do not add: write ` + "`0.0`, `double(n)` or `int(x)`" + `. Dates in tool output are strings: use ` + "`timestamp(r.date)`" + `.
- Try a script on sample data with celscript_eval.

`

// Operations are the celscript_help and celscript_eval tools.
func (e *Engine) Operations() []rpc.RPCOperation {
	yes, no := true, false
	hints := entity.MCPToolHints{Group: "celscript", ReadOnlyHint: &yes, DestructiveHint: &no, IdempotentHint: &yes, OpenWorldHint: &no, CELScript: &no}
	return []rpc.RPCOperation{
		{
			Name: helpTool, Group: hints.Group, ToolHints: hints,
			Description: "Explain CEL Script, the language of the celscript argument. With no arguments it returns the guide; topic or search describe functions.",
			Schema: rpc.Schema{Type: "object", Properties: map[string]rpc.Property{
				"topic":  {Type: "string", Description: "A function namespace such as math, or a function name"},
				"search": {Type: "string", Description: "Text to find in function names and descriptions"},
			}},
			ContextDataFunc: e.help,
		},
		{
			Name: evalTool, Group: hints.Group, ToolHints: hints,
			Description: "Run a CEL Script over sample input and return its value and type. Use it to try a script before sending it to a tool.",
			Schema: rpc.Schema{Type: "object", Required: []string{"script"}, Properties: map[string]rpc.Property{
				"script": {Type: "string", Description: "The CEL Script"},
				"input":  {Type: "object", Description: "Variables by name. A `rows` list is an iterator, as in a list tool. Whole numbers are ints: write double(x) to add them to doubles."},
			}},
			ContextDataFunc: e.eval,
		},
	}
}

type evalResult struct {
	Result any    `json:"result"`
	Type   string `json:"type"`
}

func (e *Engine) eval(ctx context.Context, flags map[string]string, _ []string) (any, error) {
	script := strings.TrimSpace(flags["script"])
	if script == "" {
		return nil, fmt.Errorf("script is required")
	}
	variables, err := evalInput(flags["input"])
	if err != nil {
		return nil, err
	}
	value, err := e.evaluate(ctx, script, variables)
	if err != nil {
		return nil, err
	}
	encoded, err := e.encode(value)
	if err != nil {
		return nil, err
	}
	return evalResult{Result: encoded, Type: typeName(value)}, nil
}

func evalInput(input string) (map[string]any, error) {
	if input == "" || input == "null" {
		return nil, nil
	}
	decoded, err := decodeJSON([]byte(input))
	if err != nil {
		return nil, fmt.Errorf("input is not JSON: %w", err)
	}
	if decoded, err = literalNumbers(decoded); err != nil {
		return nil, fmt.Errorf("input: %w", err)
	}
	variables, ok := decoded.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("input must be an object of variables, got %s", typeName(decoded))
	}
	for name, value := range variables {
		if !gomplate.IsValidCELIdentifier(name) {
			return nil, fmt.Errorf("input: %q is not a valid variable name", name)
		}
		if rows, ok := value.([]any); ok && name == "rows" {
			variables[name] = &listRows{rows: rows}
		}
	}
	return variables, nil
}

// listRows iterates sample rows the way a list tool's rows are read.
type listRows struct {
	rows []any
	read int
}

func (l *listRows) Next() bool {
	if l.read >= len(l.rows) {
		return false
	}
	l.read++
	return true
}
func (l *listRows) Row() any   { return l.rows[l.read-1] }
func (*listRows) Err() error   { return nil }
func (*listRows) Close() error { return nil }

func (e *Engine) help(ctx context.Context, flags map[string]string, _ []string) (any, error) {
	host := catalog.Host{Name: "clicky"}
	if e.options.CelEnvs != nil {
		host.CEL = e.options.CelEnvs(ctx)
	}
	built, err := catalog.Build(host)
	if err != nil {
		return nil, fmt.Errorf("describe the CEL functions: %w", err)
	}
	spec := built.Spec.CEL
	topic, search := strings.TrimSpace(flags["topic"]), strings.TrimSpace(flags["search"])
	if topic == "" && search == "" {
		return e.guide(ctx, spec)
	}
	entries := functionHelp(spec, topic, search)
	if len(entries) == 0 {
		return nil, fmt.Errorf("no CEL function matches topic %q and search %q; namespaces: %s", topic, search, strings.Join(spec.Namespaces, ", "))
	}
	if more := len(entries) - maxHelpFunctions; more > 0 {
		entries = append(entries[:maxHelpFunctions], fmt.Sprintf("%d more functions match: narrow topic or search.\n", more))
	}
	return strings.Join(entries, "\n"), nil
}

func (e *Engine) guide(ctx context.Context, spec genmonarch.CELSpec) (string, error) {
	raw, err := fs.ReadFile(gomplate.ReferenceDocs, guidePath)
	if err != nil {
		return "", fmt.Errorf("read the CEL Script guide: %w", err)
	}
	guide := string(raw)
	if body, found := strings.CutPrefix(guide, "---\n"); found {
		if _, after, closed := strings.Cut(body, "\n---\n"); closed {
			guide = after
		}
	}
	var out strings.Builder
	out.WriteString(toolGuide)
	out.WriteString(strings.TrimSpace(guide))
	fmt.Fprintf(&out, "\n\n### Functions\n\nCall celscript_help with a topic or search. Namespaces: %s.\n", strings.Join(spec.Namespaces, ", "))
	if e.options.Functions != nil {
		fmt.Fprintf(&out, "Host functions: %s.\n", strings.Join(slices.Sorted(maps.Keys(e.options.Functions(ctx))), ", "))
	}
	return out.String(), nil
}

// functionHelp describes the functions and macros that match both filters.
func functionHelp(spec genmonarch.CELSpec, topic, search string) []string {
	matches := func(name, namespace, doc string) bool {
		_, leaf, _ := strings.Cut(name, ".")
		if topic != "" && !strings.EqualFold(topic, name) && !strings.EqualFold(topic, namespace) && !strings.EqualFold(topic, leaf) {
			return false
		}
		return strings.Contains(strings.ToLower(name+"\n"+doc), strings.ToLower(search))
	}
	var entries []string
	for _, function := range spec.Functions {
		if !matches(function.Name, function.Namespace, function.Doc) {
			continue
		}
		signatures := make([]string, len(function.Overloads))
		for i, overload := range function.Overloads {
			signatures[i] = signature(function.Name, overload)
		}
		entries = append(entries, helpEntry(function.Name, function.Doc, append(signatures, function.Examples...)))
	}
	for _, macro := range spec.Macros {
		if matches(macro.Name, "", macro.Doc) {
			entries = append(entries, helpEntry(macro.Name+" (macro)", macro.Doc, macro.Examples))
		}
	}
	return entries
}

func signature(name string, overload genmonarch.Overload) string {
	args := overload.Args
	if overload.Member && len(args) > 0 {
		name, args = args[0]+"."+name, args[1:]
	}
	return fmt.Sprintf("%s(%s) -> %s", name, strings.Join(args, ", "), overload.Result)
}

func helpEntry(name, doc string, code []string) string {
	var out strings.Builder
	fmt.Fprintf(&out, "## %s\n", name)
	if doc = strings.TrimSpace(doc); doc != "" {
		out.WriteString(doc + "\n")
	}
	if len(code) > 0 {
		fmt.Fprintf(&out, "```cel\n%s\n```\n", strings.Join(code, "\n"))
	}
	return out.String()
}
