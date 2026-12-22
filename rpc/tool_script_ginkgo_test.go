package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"

	"github.com/flanksource/clicky/api"
	"github.com/flanksource/clicky/entity"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type scriptOrder struct {
	Name   string  `json:"name"`
	Amount float64 `json:"amount"`
}

// countEngine answers a rows script with the number of rows it read, and any
// other script with the value itself. "take:N" stops after N rows.
type countEngine struct{ checkErr error }

func (e countEngine) Check(context.Context, string, ...string) error { return e.checkErr }
func (countEngine) Operations() []RPCOperation                       { return nil }
func (countEngine) Run(_ context.Context, script string, variables map[string]any) (json.RawMessage, error) {
	rows, ok := variables["rows"].(ScriptRows)
	if !ok {
		return json.Marshal(variables["result"])
	}
	defer rows.Close() //nolint:errcheck
	take := -1
	if _, err := fmt.Sscanf(script, "take:%d", &take); err != nil {
		take = -1
	}
	seen := map[string]bool{}
	for take != 0 && rows.Next() {
		row, err := json.Marshal(rows.Row())
		if err != nil {
			return nil, err
		}
		if seen[string(row)] {
			return nil, fmt.Errorf("row read twice: %s", row)
		}
		seen[string(row)] = true
		take--
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return json.Marshal(len(seen))
}

// orderPages is a paged entity list over total rows; it records the offsets asked for.
func orderPages(total, pageSize int, offsets *[]string) *RPCOperation {
	return &RPCOperation{
		Name: "orders list", ResponsePaged: true, ResponseType: reflect.TypeFor[scriptOrder](),
		Schema: Schema{Type: "object", Properties: map[string]Property{"limit": {Type: "integer"}, "offset": {Type: "integer"}}},
		DataFunc: func(flags map[string]string, _ []string) (any, error) {
			*offsets = append(*offsets, flags["offset"])
			offset, _ := strconv.Atoi(flags["offset"])
			var rows []scriptOrder
			for i := offset; i < min(offset+pageSize, total); i++ {
				rows = append(rows, scriptOrder{Name: fmt.Sprintf("order-%d", i), Amount: 1})
			}
			return entity.NewPagedResult(rows, pageSize, offset, int64(total)), nil
		},
	}
}

func runToolScript(op *RPCOperation, script string, flags map[string]string) (*ToolScriptResult, error) {
	if flags == nil {
		flags = map[string]string{}
	}
	executor := NewCommandExecutor(&RPCService{}, &ExecutorConfig{Enabled: true})
	return executor.ExecuteToolScript(op, &ExecutionRequest{Flags: flags}, ToolScript{Engine: countEngine{}, Source: script})
}

func result(value, notice string) *ToolScriptResult {
	return &ToolScriptResult{Result: json.RawMessage(value), Notice: notice}
}

var _ = Describe("Scriptable", func() {
	yes, no := true, false
	data := func(map[string]string, []string) (any, error) { return nil, nil }

	DescribeTable("selects read-only tools that return structured data",
		func(op RPCOperation, hints entity.MCPToolHints, want bool) {
			got, err := Scriptable(&op, hints)
			Expect(err).NotTo(HaveOccurred())
			Expect(got).To(Equal(want))
		},
		Entry("read-only data", RPCOperation{DataFunc: data}, entity.MCPToolHints{ReadOnlyHint: &yes, DestructiveHint: &no}, true),
		Entry("read-only text", RPCOperation{}, entity.MCPToolHints{ReadOnlyHint: &yes}, false),
		Entry("a write", RPCOperation{DataFunc: data}, entity.MCPToolHints{ReadOnlyHint: &no}, false),
		Entry("no hints", RPCOperation{DataFunc: data}, entity.MCPToolHints{}, false),
		Entry("read-only but destructive", RPCOperation{DataFunc: data}, entity.MCPToolHints{ReadOnlyHint: &yes, DestructiveHint: &yes}, false),
		Entry("opted out", RPCOperation{DataFunc: data}, entity.MCPToolHints{ReadOnlyHint: &yes, CELScript: &no}, false),
		Entry("opted in", RPCOperation{DataFunc: data}, entity.MCPToolHints{CELScript: &yes}, true),
	)

	It("refuses to opt in a command that only prints", func() {
		_, err := Scriptable(&RPCOperation{Name: "report"}, entity.MCPToolHints{CELScript: &yes})
		Expect(err).To(MatchError(ContainSubstring("no structured data")))
	})
})

var _ = Describe("AddScriptProperty", func() {
	It("describes the variable and its fields", func() {
		properties := map[string]Property{}
		var offsets []string
		Expect(AddScriptProperty(orderPages(1, 1, &offsets), properties)).To(Succeed())
		Expect(properties).To(HaveKey(ScriptParam))
		Expect(properties[ScriptParam].Type).To(Equal("string"))
		Expect(properties[ScriptParam].Description).To(And(ContainSubstring("`rows`"), ContainSubstring("Fields: amount number, name string.")))
	})

	It("refuses a tool that already takes the argument", func() {
		err := AddScriptProperty(&RPCOperation{Name: "eval"}, map[string]Property{ScriptParam: {Type: "string"}})
		Expect(err).To(MatchError(ContainSubstring("collides")))
	})
})

var _ = Describe("ExecuteToolScript", func() {
	It("reads every page of an entity list", func() {
		var offsets []string
		got, err := runToolScript(orderPages(250, 100, &offsets), "count", nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(result("250", "")))
		Expect(offsets).To(Equal([]string{"", "100", "200"}))
	})

	It("fetches no page the script does not reach", func() {
		var offsets []string
		got, err := runToolScript(orderPages(250, 100, &offsets), "take:5", nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(result("5", "")))
		Expect(offsets).To(HaveLen(1))
	})

	It("says how many rows an explicit limit left out", func() {
		var offsets []string
		got, err := runToolScript(orderPages(250, 100, &offsets), "count", map[string]string{"limit": "150"})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(result("150", "script read 150 of 250 rows")))
	})

	It("says nothing when the limit left nothing out", func() {
		var offsets []string
		got, err := runToolScript(orderPages(150, 100, &offsets), "count", map[string]string{"limit": "150"})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(result("150", "")))
	})

	DescribeTable("fails rather than script a partial list",
		func(change func(*RPCOperation), message string) {
			var offsets []string
			op := orderPages(250, 100, &offsets)
			change(op)
			_, err := runToolScript(op, "count", nil)
			Expect(err).To(MatchError(ContainSubstring(message)))
		},
		Entry("when there is no offset to continue with", func(op *RPCOperation) {
			delete(op.Schema.Properties, "offset")
		}, "takes no offset"),
		Entry("when the list ignores the offset", func(op *RPCOperation) {
			first := op.DataFunc
			op.DataFunc = func(map[string]string, []string) (any, error) { return first(map[string]string{}, nil) }
		}, "answered from 0"),
		Entry("when a page is empty before the total", func(op *RPCOperation) {
			first := op.DataFunc
			op.DataFunc = func(flags map[string]string, args []string) (any, error) {
				if flags["offset"] == "" {
					return first(flags, args)
				}
				return entity.NewPagedResult([]scriptOrder{}, 100, 100, 250), nil
			}
		}, "no rows at offset 100 of 250"),
		Entry("when a later page fails", func(op *RPCOperation) {
			first := op.DataFunc
			op.DataFunc = func(flags map[string]string, args []string) (any, error) {
				if flags["offset"] == "200" {
					return nil, errors.New("connection reset")
				}
				return first(flags, args)
			}
		}, "connection reset"),
	)

	It("checks the offset of the first page too", func() {
		var offsets []string
		op := orderPages(250, 100, &offsets)
		got, err := runToolScript(op, "count", map[string]string{"offset": "200"})
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(result("50", "")))

		first := op.DataFunc
		op.DataFunc = func(map[string]string, []string) (any, error) { return first(map[string]string{}, nil) }
		_, err = runToolScript(op, "count", map[string]string{"offset": "200"})
		Expect(err).To(MatchError(ContainSubstring("asked for rows from offset 200 but answered from 0")))
	})

	It("reads an unpaged list, and warns when it is as long as the tool's own limit", func() {
		op := &RPCOperation{Name: "files list", Clicky: &entity.ClickyOperationMeta{Verb: "list"},
			DataFunc: func(map[string]string, []string) (any, error) { return []string{"a", "b"}, nil }}
		got, err := runToolScript(op, "count", nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(result("2", "")))

		op.Schema.Properties = map[string]Property{"limit": {Type: "integer", Default: 2}}
		got, err = runToolScript(op, "count", nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Notice).To(ContainSubstring("more rows may exist"))
	})

	Describe("over a PagedFunc", func() {
		var requested entity.PageRequest
		var rows *staticRows
		export := func(size, ceiling int) *RPCOperation {
			rows = &staticRows{columns: []api.ColumnDef{{Name: "n"}}}
			for i := range size {
				rows.rows = append(rows.rows, map[string]any{"n": i})
			}
			return &RPCOperation{Name: "records", PagedFunc: func(_ context.Context, req entity.PageRequest, flags map[string]string) (entity.PageResponse, error) {
				requested = req
				Expect(flags).To(Equal(map[string]string{"account": "example"}))
				return entity.PageResponse{Rows: rows, Mode: entity.ModeStreaming, Ceiling: ceiling}, nil
			}}
		}

		It("asks for all rows and closes them", func() {
			got, err := runToolScript(export(300, 1000), "count", map[string]string{"account": "example"})
			Expect(err).NotTo(HaveOccurred())
			Expect(got).To(Equal(result("300", "")))
			Expect(requested.Scope).To(Equal(entity.ScopeAll))
			Expect(rows.closes).To(Equal(1))
		})

		It("says when the operation's ceiling cut the rows", func() {
			got, err := runToolScript(export(300, 200), "count", map[string]string{"account": "example"})
			Expect(err).NotTo(HaveOccurred())
			Expect(got).To(Equal(result("200", "script read 200 rows: more rows exist")))
		})

		It("applies the lower of limit and ceiling", func() {
			got, err := runToolScript(export(300, 200), "count", map[string]string{"account": "example", "limit": "10"})
			Expect(err).NotTo(HaveOccurred())
			Expect(got.Result).To(MatchJSON("10"))
		})

		It("refuses a position", func() {
			_, err := runToolScript(export(3, 0), "count", map[string]string{"cursor": "abc"})
			Expect(err).To(MatchError(ContainSubstring("drop cursor")))
		})
	})

	It("never runs the command when the script does not compile", func() {
		ran := false
		op := &RPCOperation{Name: "stack get", DataFunc: func(map[string]string, []string) (any, error) {
			ran = true
			return nil, nil
		}}
		executor := NewCommandExecutor(&RPCService{}, &ExecutorConfig{Enabled: true})
		_, err := executor.ExecuteToolScript(op, &ExecutionRequest{}, ToolScript{Engine: countEngine{checkErr: errors.New("line 1, column 3: oops")}, Source: "x ="})
		Expect(err).To(MatchError(And(ContainSubstring("was not run"), ContainSubstring("line 1, column 3"))))
		Expect(ran).To(BeFalse())
	})

	It("passes a single value as the result", func() {
		op := &RPCOperation{Name: "order get", DataFunc: func(map[string]string, []string) (any, error) {
			return scriptOrder{Name: "a", Amount: 2.5}, nil
		}}
		got, err := runToolScript(op, "result", nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(result(`{"name":"a","amount":2.5}`, "")))
	})
})

var _ = Describe("TakeScript", func() {
	It("splits the script from the arguments without changing them", func() {
		input := map[string]any{"id": "a", ScriptParam: " return 1 "}
		script, rest, err := TakeScript(input)
		Expect(err).NotTo(HaveOccurred())
		Expect(script).To(Equal("return 1"))
		Expect(rest).To(Equal(map[string]any{"id": "a"}))
		Expect(input).To(HaveLen(2))
	})

	It("refuses a script that is not text", func() {
		_, _, err := TakeScript(map[string]any{ScriptParam: 1})
		Expect(err).To(MatchError(ContainSubstring("must be a string")))
	})
})
