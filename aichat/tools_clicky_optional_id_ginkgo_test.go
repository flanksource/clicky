package aichat_test

import (
	"context"

	"github.com/flanksource/captain/pkg/api"
	"github.com/flanksource/clicky"
	clickyaichat "github.com/flanksource/clicky/aichat"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

// An optional entity id (`pr status [id]`) is query-only over HTTP, but a tool
// call has no query string: the chat tool must declare it as an optional input
// and deliver it to the action as the CLI positional would.
var _ = Describe("optional-id entity actions as chat tools", Ordered, func() {
	const (
		entityName = "tool-optional-id-chat"
		prID       = "pr-1234"
	)

	var (
		tools            map[string]api.ToolDefinition
		statusID, closed string
	)

	BeforeAll(func(ctx SpecContext) {
		clicky.NewEntity[toolTodo, struct{}, any](entityName).
			List(func(struct{}) ([]toolTodo, error) { return nil, nil }).
			WithAction(clicky.ActionWithContext("status", func(_ context.Context, id string, _ map[string]string) (any, error) {
				statusID = id
				return id, nil
			}).WithOptionalID()).
			WithAction(clicky.ActionWithContext("close", func(_ context.Context, id string, _ map[string]string) (any, error) {
				closed = id
				return id, nil
			})).
			Register()
		root := &cobra.Command{Use: "example"}
		clicky.GenerateCLI(root)
		provider, err := clickyaichat.NewCobraToolProvider(clickyaichat.CobraToolProviderOptions{Root: root})
		Expect(err).NotTo(HaveOccurred())
		set, err := provider.ToolSet(ctx)
		Expect(err).NotTo(HaveOccurred())
		tools = map[string]api.ToolDefinition{}
		for _, definition := range set.Definitions {
			tools[definition.Name] = definition
		}
		Expect(tools).To(HaveKey(entityName + "_status"))
		Expect(tools).To(HaveKey(entityName + "_close"))
	})

	BeforeEach(func() { statusID, closed = "unset", "unset" })

	It("declares the optional id as an optional input", func() {
		schema := tools[entityName+"_status"].InputSchema
		Expect(schema["properties"]).To(HaveKeyWithValue("id", HaveKeyWithValue("type", "string")))
		Expect(schema).NotTo(HaveKeyWithValue("required", ContainElement("id")))
	})

	It("keeps a required id required", func() {
		schema := tools[entityName+"_close"].InputSchema
		Expect(schema["properties"]).To(HaveKey("id"))
		Expect(schema["required"]).To(ContainElement("id"))
	})

	DescribeTable("delivers the optional id to the action",
		func(ctx SpecContext, input map[string]any, want string) {
			_, err := tools[entityName+"_status"].Handler(ctx, input)
			Expect(err).NotTo(HaveOccurred())
			Expect(statusID).To(Equal(want))
		},
		Entry("with an id", map[string]any{"id": prID}, prID),
		Entry("without an id", map[string]any{}, ""),
	)

	It("delivers a required id to the action", func(ctx SpecContext) {
		_, err := tools[entityName+"_close"].Handler(ctx, map[string]any{"id": prID})
		Expect(err).NotTo(HaveOccurred())
		Expect(closed).To(Equal(prID))
	})
})
