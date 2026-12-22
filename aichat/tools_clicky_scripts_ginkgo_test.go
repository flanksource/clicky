package aichat_test

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/flanksource/captain/pkg/api"
	"github.com/flanksource/clicky"
	clickyaichat "github.com/flanksource/clicky/aichat"
	"github.com/flanksource/clicky/celscript"
	"github.com/flanksource/clicky/entity"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

type chatInvoice struct {
	ID     string  `json:"id"`
	Amount float64 `json:"amount"`
}

func (i chatInvoice) GetID() string   { return i.ID }
func (i chatInvoice) GetName() string { return i.ID }

type chatInvoiceOpts struct {
	Limit  int `flag:"limit" help:"Maximum rows"`
	Offset int `flag:"offset" help:"Rows to skip"`
}

var _ = Describe("chat tool scripts", Ordered, func() {
	const name = "chat-script-invoice"
	const total = "let t = 0.0\nfor r in rows { t += r.amount }\nreturn t"
	var root *cobra.Command

	BeforeAll(func() {
		clicky.NewEntity[chatInvoice, chatInvoiceOpts, any](name).
			ListPaged(func(opts chatInvoiceOpts) (entity.PagedResult[chatInvoice], error) {
				var rows []chatInvoice
				for i := opts.Offset; i < min(opts.Offset+100, 250); i++ {
					rows = append(rows, chatInvoice{ID: fmt.Sprint(i), Amount: 2})
				}
				return entity.NewPagedResult(rows, 100, opts.Offset, 250), nil
			}).
			Get(func(id string) (any, error) { return chatInvoice{ID: id, Amount: 7}, nil }).
			Delete(func(string) error { return nil }).
			Register()
		root = &cobra.Command{Use: "app"}
		clicky.GenerateCLI(root)
	})

	tools := func(options clickyaichat.CobraToolProviderOptions) map[string]api.ToolDefinition {
		options.Root = root
		provider, err := clickyaichat.NewCobraToolProvider(options)
		Expect(err).NotTo(HaveOccurred())
		set, err := provider.ToolSet(context.Background())
		Expect(err).NotTo(HaveOccurred())
		byName := map[string]api.ToolDefinition{}
		for _, definition := range set.Definitions {
			byName[definition.Name] = definition
		}
		return byName
	}
	properties := func(tool api.ToolDefinition) map[string]any {
		return tool.InputSchema["properties"].(map[string]any)
	}
	scripts := clickyaichat.CobraToolProviderOptions{Scripts: celscript.New(celscript.Options{})}
	call := func(tool api.ToolDefinition, input map[string]any) string {
		out, err := tool.Handler(context.Background(), input)
		Expect(err).NotTo(HaveOccurred())
		encoded, err := json.Marshal(out)
		Expect(err).NotTo(HaveOccurred())
		return string(encoded)
	}

	It("changes nothing when it is off", func() {
		off := tools(clickyaichat.CobraToolProviderOptions{})
		Expect(off).NotTo(HaveKey("celscript_help"))
		Expect(properties(off[name])).NotTo(HaveKey("celscript"))
	})

	It("offers the script on read-only data tools only, and adds the help tools", func() {
		on := tools(scripts)
		Expect(properties(on[name])).To(HaveKey("celscript"))
		Expect(properties(on[name+"_get"])).To(HaveKey("celscript"))
		Expect(properties(on[name+"_delete"])).NotTo(HaveKey("celscript"))
		Expect(properties(on["celscript_eval"])).To(And(HaveKey("script"), Not(HaveKey("celscript"))))
		Expect(*on["celscript_help"].ReadOnlyHint).To(BeTrue())
	})

	It("does not give the help tools a working directory", func() {
		options := scripts
		options.WorkingDirFlag, options.WorkingDirRoot = "cwd", GinkgoT().TempDir()
		Expect(properties(tools(options)["celscript_help"])).NotTo(HaveKey("cwd"))
	})

	It("returns the values the MCP server returns", func() {
		on := tools(scripts)
		Expect(call(on[name], map[string]any{"celscript": total})).To(MatchJSON(`{"result":500}`))
		Expect(call(on[name+"_get"], map[string]any{"id": "x", "celscript": "result.amount * 2.0"})).To(MatchJSON(`{"result":14}`))
		Expect(call(on["celscript_eval"], map[string]any{"script": "n + 1", "input": map[string]any{"n": 1}})).To(MatchJSON(`{"result":2,"type":"int"}`))
	})

	It("ignores a blank script", func() {
		Expect(call(tools(scripts)[name+"_get"], map[string]any{"id": "x", "celscript": " "})).To(ContainSubstring(`"amount":7`))
	})

	It("returns a script mistake as an error", func() {
		out, err := tools(scripts)[name].Handler(context.Background(), map[string]any{"celscript": "rows.nope()"})
		Expect(err).To(MatchError(ContainSubstring("was not run")))
		Expect(out).To(BeNil())
	})
})
