package aichat_test

import (
	"github.com/flanksource/clicky"
	clickyaichat "github.com/flanksource/clicky/aichat"
	clickymcp "github.com/flanksource/clicky/mcp"
	"github.com/flanksource/clicky/rpc"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

// A Plain sub command mounted under an entity is off HTTP and OpenAPI but is
// still a CLI command and a tool, on MCP and in the in-process chat catalog
// alike. Local-only commands stay off every served surface.
var _ = Describe("plain sub commands under an entity as tools", Ordered, func() {
	const entityName = "plain-tool-spec"

	var root *cobra.Command

	BeforeAll(func() {
		clicky.NewEntity[toolTodo, struct{}, any](entityName).
			List(func(struct{}) ([]toolTodo, error) { return nil, nil }).
			Register()
		// A builder, not one instance: other specs generate their own roots.
		clicky.RegisterSubCommandFn(entityName, func(parent *cobra.Command) {
			parent.AddCommand(&cobra.Command{Use: "report", RunE: func(*cobra.Command, []string) error { return nil }})
		}, clicky.SubCommandOptions{Plain: true})
		root = &cobra.Command{Use: "app"}
		admin := &cobra.Command{Use: "admin-token", RunE: func(*cobra.Command, []string) error { return nil }}
		clicky.MarkLocalOnly(admin)
		root.AddCommand(admin)
		clicky.GenerateCLI(root)
	})

	It("is a chat tool, while a local-only command is not", func(ctx SpecContext) {
		provider, err := clickyaichat.NewCobraToolProvider(clickyaichat.CobraToolProviderOptions{Root: root})
		Expect(err).NotTo(HaveOccurred())
		set, err := provider.ToolSet(ctx)
		Expect(err).NotTo(HaveOccurred())
		var names []string
		for _, definition := range set.Definitions {
			names = append(names, definition.Name)
		}
		Expect(names).To(ContainElement(entityName + "_report"))
		Expect(names).NotTo(ContainElement("admin-token"))
	})

	It("is an MCP tool", func() {
		config := clickymcp.DefaultConfig()
		config.Tools.AutoExpose = true
		registry := clickymcp.NewToolRegistry(config)
		Expect(registry.RegisterCommandTree(root)).To(Succeed())
		_, ok := registry.GetTool(entityName + " report")
		Expect(ok).To(BeTrue())
	})

	It("is not an HTTP operation", func() {
		service, err := rpc.NewConverter(rpc.DefaultConfig()).ConvertCommandTree(root)
		Expect(err).NotTo(HaveOccurred())
		var names []string
		for _, op := range service.Operations {
			names = append(names, op.Name)
		}
		Expect(names).To(ContainElement(entityName))
		Expect(names).NotTo(ContainElement(entityName + " report"))
		Expect(names).NotTo(ContainElement("admin-token"))
	})
})
