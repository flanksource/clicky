package mcp

import (
	"context"
	"maps"
	"slices"

	"github.com/flanksource/clicky"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

type typedStatusFlags struct {
	Head  string   `flag:"head"`
	Whole bool     `flag:"whole"`
	Paths []string `flag:"paths"`
}

func (typedStatusFlags) ClickyActionFlags() {}

type optionalIDPR struct{ ID string }

func (p optionalIDPR) GetID() string   { return p.ID }
func (p optionalIDPR) GetName() string { return p.ID }

// An optional entity id (`pr status [id]`) is query-only over HTTP, but a tool
// call has no query string: the MCP tool must declare it as an optional input
// and deliver it to the action as the CLI positional would.
var _ = Describe("optional-id entity actions as MCP tools", Ordered, func() {
	const prID = "pr-1234"

	var got typedStatusFlags
	var (
		server           *MCPServer
		status, closePR  *ToolDefinition
		statusID, closed string
	)

	BeforeAll(func() {
		clicky.NewEntity[optionalIDPR, struct{}, any]("tool-optional-id-pr").
			List(func(struct{}) ([]optionalIDPR, error) { return nil, nil }).
			WithAction(clicky.TypedActionWithContext("inspect-status", typedStatusFlags{}, func(_ context.Context, _ string, opts typedStatusFlags) (string, error) {
				got = opts
				return opts.Head, nil
			})).
			WithAction(clicky.ActionWithContext("status", func(_ context.Context, id string, _ map[string]string) (any, error) {
				statusID = id
				return id, nil
			}).WithOptionalID()).
			WithAction(clicky.ActionWithContext("close", func(_ context.Context, id string, _ map[string]string) (any, error) {
				closed = id
				return id, nil
			})).
			Register()
		root := &cobra.Command{Use: "app"}
		clicky.GenerateCLI(root)
		config := DefaultConfig()
		config.Tools.AutoExpose = true
		config.Security.RequireConfirmation = false
		server = NewMCPServer(config, root)
		Expect(server.Initialize()).To(Succeed())
		var ok bool
		status, ok = server.registry.GetTool("tool-optional-id-pr status")
		Expect(ok).To(BeTrue(), "status tool among %v", slices.Sorted(maps.Keys(server.registry.GetTools())))
		closePR, ok = server.registry.GetTool("tool-optional-id-pr close")
		Expect(ok).To(BeTrue(), "close tool")
	})

	BeforeEach(func() { statusID, closed = "unset", "unset" })

	It("delivers typed flags and resets them between MCP calls", func() {
		tool, ok := server.registry.GetTool("tool-optional-id-pr inspect-status")
		Expect(ok).To(BeTrue())
		for _, want := range []typedStatusFlags{{"candidate", true, []string{"a", "b"}}, {"next", false, nil}} {
			args := map[string]any{"id": prID, "head": want.Head}
			if want.Whole {
				args["whole"] = true
				args["paths"] = []any{"a", "b"}
			}
			result, err := server.executeToolWithTaskManager(context.Background(), tool, args)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.IsError).To(BeFalse(), "%v", result.Content)
			Expect(got).To(Equal(want))
		}
	})
	It("declares the optional id as an optional input", func() {
		Expect(status.InputSchema.Properties).To(HaveKeyWithValue("id", Property{Type: "string", Description: "Positional argument from command"}))
		Expect(status.InputSchema.Required).NotTo(ContainElement("id"))
	})

	It("keeps a required id required", func() {
		Expect(closePR.InputSchema.Properties).To(HaveKey("id"))
		Expect(closePR.InputSchema.Required).To(ContainElement("id"))
	})

	DescribeTable("delivers the optional id to the action",
		func(args map[string]any, want string) {
			result, err := server.executeToolWithTaskManager(context.Background(), status, args)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.IsError).To(BeFalse(), "%v", result.Content)
			Expect(statusID).To(Equal(want))
		},
		Entry("with an id", map[string]any{"id": prID}, prID),
		Entry("without an id", map[string]any{}, ""),
	)

	It("delivers a required id to the action", func() {
		result, err := server.executeToolWithTaskManager(context.Background(), closePR, map[string]any{"id": prID})
		Expect(err).NotTo(HaveOccurred())
		Expect(result.IsError).To(BeFalse(), "%v", result.Content)
		Expect(closed).To(Equal(prID))
	})
})
