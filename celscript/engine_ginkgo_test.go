package celscript_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"github.com/flanksource/clicky/celscript"
	"github.com/flanksource/clicky/rpc"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestCELScript(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "CEL Script tools")
}

type price string

// MarshalJSON writes a shape that reflection over the Go type would not find.
func (p price) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{"text": string(p)})
}

type order struct {
	ID     string            `json:"id"`
	Amount float64           `json:"amount"`
	Items  int               `json:"items"`
	Note   string            `json:"note,omitempty"`
	Price  price             `json:"price"`
	Extra  map[string]any    `json:"extra"`
	Tags   map[string]string `json:"tags"`
}

func (o order) GetID() string   { return o.ID }
func (o order) GetName() string { return o.ID }

// orders yields size orders of 1.0 each, and fails after failAfter when it is set.
type orders struct {
	size, failAfter, read, closes int
	delay                         time.Duration
	err                           error
}

func (o *orders) Next() bool {
	time.Sleep(o.delay)
	if o.failAfter > 0 && o.read == o.failAfter {
		o.err = errors.New("connection reset")
		return false
	}
	if o.read >= o.size {
		return false
	}
	o.read++
	return true
}
func (o *orders) Row() any {
	return order{ID: "o", Amount: 1, Items: o.read, Extra: map[string]any{"rate": 2.0}}
}
func (o *orders) Err() error   { return o.err }
func (o *orders) Close() error { o.closes++; return nil }

func run(rows *orders, script string) (string, error) {
	return runWith(celscript.Options{}, rows, script)
}

func runWith(options celscript.Options, rows *orders, script string) (string, error) {
	out, err := celscript.New(options).Run(context.Background(), script, map[string]any{"rows": rows})
	return string(out), err
}

var _ = Describe("Scripts over rows", func() {
	It("totals a large list one row at a time", func() {
		rows := &orders{size: 100_000}
		out, err := run(rows, "let t = 0.0\nfor r in rows { t += r.amount }\nreturn t")
		Expect(err).NotTo(HaveOccurred())
		Expect(out).To(Equal("100000"))
		Expect(rows.closes).To(Equal(1))
	})

	It("stops reading at break", func() {
		rows := &orders{size: 100_000}
		out, err := run(rows, "let n = 0\nfor r in rows {\n  n += 1\n  if n == 3 { break }\n}\nreturn n")
		Expect(err).NotTo(HaveOccurred())
		Expect(out).To(Equal("3"))
		Expect(rows.read).To(Equal(3))
		Expect(rows.closes).To(Equal(1))
	})

	DescribeTable("evaluates",
		func(script, want string) {
			out, err := run(&orders{size: 4}, script)
			Expect(err).NotTo(HaveOccurred())
			Expect(out).To(MatchJSON(want))
		},
		Entry("a filter and size", "rows.filter(r, r.items > 2).size()", "2"),
		Entry("a map", "rows.map(r, r.items)", "[1,2,3,4]"),
		Entry("a group by a number", "let by = {}\nfor r in rows { by[r.items % 2] = by[?(r.items % 2)].orValue(0) + 1 }\nreturn by", `{"0":2,"1":2}`),
		Entry("whole floats stay doubles", "rows.exists(r, type(r.amount) != double || type(r.extra.rate) != double)", "false"),
		Entry("an absent field with a default", "rows.map(r, r.?note.orValue('none'))[0]", `"none"`),
		Entry("a field written by MarshalJSON", "rows.map(r, r.price.text)[0]", `""`),
		Entry("a plain expression with a comment on its first line", "rows // every row\n  .map(r, r.items)", "[1,2,3,4]"),
	)

	DescribeTable("fails instead of answering wrongly",
		func(rows *orders, script, message string) {
			out, err := run(rows, script)
			Expect(err).To(MatchError(ContainSubstring(message)), "result: %s", out)
			Expect(rows.closes).To(Equal(1))
		},
		Entry("a second loop", &orders{size: 2}, "let n = 0\nfor r in rows { n += 1 }\nfor r in rows { n += 1 }\nreturn n", "only once"),
		Entry("a second macro whose body ignores the row", &orders{size: 2}, "rows.map(r, 1).size() + rows.map(r, 1).size()", "only once"),
		Entry("size()", &orders{size: 2}, "rows.size()", "no such overload"),
		Entry("size(rows)", &orders{size: 2}, "size(rows)", "no such overload"),
		Entry("an index", &orders{size: 2}, "rows[0]", "no such key"),
		Entry("an addition", &orders{size: 2}, "rows + [1]", "no such overload"),
		Entry("in", &orders{size: 2}, "1 in rows", "no such overload"),
		Entry("a comparison", &orders{size: 2}, "rows == []", "iterator"),
		Entry("returning the rows", &orders{size: 2}, "rows", "iterator"),
		Entry("returning the rows in a map", &orders{size: 2}, "{'all': rows}", "iterator"),
		Entry("encoding the rows", &orders{size: 2}, "toJSON(rows)", ""),
		Entry("a misspelt field", &orders{size: 2}, "let t = 0.0\nfor r in rows { t += r.amout }\nreturn t", "amout"),
		Entry("a page that fails", &orders{size: 9, failAfter: 3}, "let n = 0\nfor r in rows { n += 1 }\nreturn n", "connection reset"),
		Entry("a page that fails under a macro that ignores the row", &orders{size: 9, failAfter: 3}, "rows.map(r, 1).size()", "connection reset"),
		Entry("a compile error", &orders{size: 2}, "let t = 0\nreturn t + nope", "line 2, column 12"),
	)

	It("bounds the result", func() {
		_, err := runWith(celscript.Options{MaxOutputBytes: 100}, &orders{size: 1000}, "rows.map(r, r.items)")
		Expect(err).To(MatchError(ContainSubstring("more than the 100 allowed")))
	})

	It("stops reading rows at the timeout", func() {
		rows := &orders{size: 1_000_000, delay: 5 * time.Millisecond}
		_, err := runWith(celscript.Options{Timeout: 50 * time.Millisecond}, rows, "let n = 0\nfor r in rows { n += 1 }\nreturn n")
		Expect(err).To(MatchError(ContainSubstring("longer than 50ms")))
	})

	It("reports a cancelled call as cancelled", func() {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := celscript.New(celscript.Options{}).Run(ctx, "rows.map(r, 1)", map[string]any{"rows": &orders{size: 5}})
		Expect(err).To(MatchError(context.Canceled))
	})

	It("turns a panic in a host function into an error", func() {
		options := celscript.Options{CelEnvs: func(context.Context) []cel.EnvOption {
			return []cel.EnvOption{cel.Function("boom", cel.Overload("boom", nil, cel.IntType,
				cel.FunctionBinding(func(...ref.Val) ref.Val { panic("kaboom") })))}
		}}
		_, err := runWith(options, &orders{size: 1}, "let n = boom()\nreturn n")
		Expect(err).To(MatchError(ContainSubstring("kaboom")))
	})
})

var _ = Describe("Scripts over a result", func() {
	It("reads the value's JSON fields with their Go number types", func() {
		value := &order{ID: "a", Amount: 5, Items: 2, Tags: map[string]string{"team": "core"}}
		out, err := celscript.New(celscript.Options{}).Run(context.Background(),
			`{"next": result.amount + 0.5, "items": result.items + 1, "team": result.tags.team}`, map[string]any{"result": value})
		Expect(err).NotTo(HaveOccurred())
		Expect(string(out)).To(MatchJSON(`{"next":5.5,"items":3,"team":"core"}`))
	})
})

var _ = Describe("The tools", func() {
	call := func(options celscript.Options, name string, input map[string]any) (any, error) {
		for _, op := range celscript.New(options).Operations() {
			if op.Name != name {
				continue
			}
			request, err := rpc.ToolExecutionRequest(&op, input)
			Expect(err).NotTo(HaveOccurred())
			data, _, err := rpc.NewCommandExecutor(&rpc.RPCService{}, &rpc.ExecutorConfig{Enabled: true}).ExecuteCommand(&op, request)
			return data, err
		}
		Fail("no tool named " + name)
		return nil, nil
	}
	double := celscript.Options{CelEnvs: func(context.Context) []cel.EnvOption {
		return []cel.EnvOption{cel.Function("acme.double", cel.FunctionDocs("Doubles a number."), cel.Overload("acme_double", []*cel.Type{cel.IntType}, cel.IntType,
			cel.UnaryBinding(func(v ref.Val) ref.Val { return v.(types.Int) * 2 })))}
	}}

	DescribeTable("celscript_eval returns the value and its type",
		func(script string, input map[string]any, want string) {
			out, err := call(double, "celscript_eval", map[string]any{"script": script, "input": input})
			Expect(err).NotTo(HaveOccurred())
			Expect(json.Marshal(out)).To(MatchJSON(want))
		},
		Entry("without input", "1 + 1", nil, `{"result":2,"type":"int"}`),
		Entry("with rows as an iterator", "rows.map(r, r.n)", map[string]any{"rows": []any{map[string]any{"n": 1.5}}}, `{"result":[1.5],"type":"list"}`),
		Entry("with a host function", "acme.double(n)", map[string]any{"n": 4}, `{"result":8,"type":"int"}`),
		Entry("null", "null", nil, `{"result":null,"type":"null"}`),
	)

	DescribeTable("celscript_eval reports mistakes",
		func(input map[string]any, message string) {
			_, err := call(celscript.Options{}, "celscript_eval", input)
			Expect(err).To(MatchError(ContainSubstring(message)))
		},
		Entry("a missing script", map[string]any{}, "script is required"),
		Entry("a position", map[string]any{"script": "let x = 1\nreturn x + 'a'"}, "line 2, column 10"),
		Entry("size of rows, as a list tool would", map[string]any{"script": "rows.size()", "input": map[string]any{"rows": []any{1}}}, "no such overload"),
		Entry("a reserved variable name", map[string]any{"script": "1", "input": map[string]any{"let": 1}}, "not a valid variable name"),
		Entry("input that is not an object", map[string]any{"script": "1", "input": "[1]"}, "must be an object"),
	)

	It("celscript_help returns the guide", func() {
		out, err := call(celscript.Options{}, "celscript_help", nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(out).To(And(HavePrefix("# CEL Script in tools"), ContainSubstring("Script statements"), ContainSubstring("Namespaces: "), Not(ContainSubstring("weight:"))))
		Expect(len(out.(string))).To(BeNumerically("<", 12_000))
	})

	It("celscript_help describes matching functions, the host's included", func() {
		out, err := call(double, "celscript_help", map[string]any{"topic": "acme"})
		Expect(err).NotTo(HaveOccurred())
		Expect(out).To(And(ContainSubstring("acme.double(int) -> int"), ContainSubstring("Doubles a number.")))

		out, err = call(celscript.Options{}, "celscript_help", map[string]any{"search": "percentile"})
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.ToLower(out.(string))).To(ContainSubstring("percentile("))
	})

	It("celscript_help names the namespaces when nothing matches", func() {
		_, err := call(celscript.Options{}, "celscript_help", map[string]any{"search": "zzzz"})
		Expect(err).To(MatchError(ContainSubstring("namespaces: ")))
	})
})
