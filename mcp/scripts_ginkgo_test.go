package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/flanksource/clicky"
	"github.com/flanksource/clicky/celscript"
	"github.com/flanksource/clicky/entity"
	"github.com/flanksource/clicky/rpc"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

type scriptInvoice struct {
	ID     string  `json:"id"`
	Amount float64 `json:"amount"`
}

func (i scriptInvoice) GetID() string   { return i.ID }
func (i scriptInvoice) GetName() string { return i.ID }

type scriptInvoiceOpts struct {
	Limit  int `flag:"limit" help:"Maximum rows"`
	Offset int `flag:"offset" help:"Rows to skip"`
}

var _ = Describe("MCP tool scripts", Ordered, func() {
	const name = "script-invoice"
	const total = "let t = 0.0\nfor r in rows { t += r.amount }\nreturn t"
	var root *cobra.Command

	BeforeAll(func() {
		clicky.NewEntity[scriptInvoice, scriptInvoiceOpts, any](name).
			ListPaged(func(opts scriptInvoiceOpts) (entity.PagedResult[scriptInvoice], error) {
				var rows []scriptInvoice
				for i := opts.Offset; i < min(opts.Offset+100, 250); i++ {
					rows = append(rows, scriptInvoice{ID: fmt.Sprint(i), Amount: 2})
				}
				return entity.NewPagedResult(rows, 100, opts.Offset, 250), nil
			}).
			Get(func(id string) (any, error) { return scriptInvoice{ID: id, Amount: 7}, nil }).
			Delete(func(string) error { return nil }).
			Register()
		root = &cobra.Command{Use: "app"}
		root.AddCommand(&cobra.Command{Use: "print", Run: func(*cobra.Command, []string) {}})
		clicky.GenerateCLI(root)
	})

	serve := func(configure func(*Builder)) *MCPServer {
		builder := NewMcpServer(root).AutoExpose()
		builder.Config().Security.RequireConfirmation = false
		configure(builder)
		server, err := builder.Build()
		Expect(err).NotTo(HaveOccurred())
		return server
	}
	scripted := func(builder *Builder) { builder.WithScripts(celscript.New(celscript.Options{})) }
	takers := func(server *MCPServer) []string {
		var names []string
		for name, tool := range server.registry.GetTools() {
			if _, takes := tool.InputSchema.Properties[rpc.ScriptParam]; takes {
				names = append(names, name)
			}
		}
		return names
	}
	call := func(server *MCPServer, tool string, args map[string]any) (string, bool) {
		response, err := server.handleToolsCall(context.Background(), JSONRPCRequest{Params: ToolCallParams{Name: tool, Arguments: args}})
		Expect(err).NotTo(HaveOccurred())
		result, ok := response.Result.(*ToolCallResult)
		Expect(ok).To(BeTrue(), "%T", response.Result)
		Expect(result.Content).To(HaveLen(1))
		return result.Content[0].Text, result.IsError
	}

	It("changes nothing when it is off", func() {
		server := serve(func(*Builder) {})
		Expect(takers(server)).To(BeEmpty())
		Expect(server.registry.GetTools()).NotTo(HaveKey("celscript_eval"))
	})

	It("offers the script on read-only data tools only, and adds the help tools", func() {
		server := serve(scripted)
		names := takers(server)
		Expect(names).To(ContainElements(name+" list", name+" get"))
		for _, other := range []string{name + " delete", "print", "celscript_help", "celscript_eval"} {
			Expect(server.registry.GetTools()).To(HaveKey(other))
			Expect(names).NotTo(ContainElement(other))
		}
	})

	It("honors excluded tools and ignored params", func() {
		server := serve(func(builder *Builder) {
			scripted(builder)
			builder.WithExclude("celscript_eval").IgnoreParams(name+" get", "celscript")
		})
		Expect(server.registry.GetTools()).NotTo(HaveKey("celscript_eval"))
		Expect(takers(server)).NotTo(ContainElement(name + " get"))
	})

	It("keeps the engine when the persisted config is merged, and does not persist it", func() {
		config := DefaultConfig()
		mergeInitialConfig(config, NewMcpServer().WithScripts(celscript.New(celscript.Options{})).Config())
		Expect(config.Tools.Scripts).NotTo(BeNil())
		encoded, err := json.Marshal(config)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(encoded)).NotTo(ContainSubstring("cripts"))
	})

	It("runs the script over every page", func() {
		text, failed := call(serve(scripted), name+" list", map[string]any{"celscript": total})
		Expect(failed).To(BeFalse(), text)
		Expect(text).To(MatchJSON(`{"result":500}`))
	})

	It("runs the script over one entity", func() {
		text, failed := call(serve(scripted), name+" get", map[string]any{"id": "x", "celscript": "result.amount * 2.0"})
		Expect(failed).To(BeFalse(), text)
		Expect(text).To(MatchJSON(`{"result":14}`))
	})

	It("reports a script mistake as a tool error", func() {
		text, failed := call(serve(scripted), name+" list", map[string]any{"celscript": "rows.nope()"})
		Expect(failed).To(BeTrue())
		Expect(text).To(ContainSubstring("was not run"))
	})

	It("evaluates and explains", func() {
		server := serve(scripted)
		text, failed := call(server, "celscript_eval", map[string]any{"script": "n + 1", "input": map[string]any{"n": 1}})
		Expect(failed).To(BeFalse(), text)
		Expect(text).To(MatchJSON(`{"result":2,"type":"int"}`))
		text, failed = call(server, "celscript_help", nil)
		Expect(failed).To(BeFalse(), text)
		Expect(text).To(HavePrefix("# CEL Script in tools"))
	})
})
