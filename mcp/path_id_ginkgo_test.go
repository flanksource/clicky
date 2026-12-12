package mcp

import (
	"context"

	"github.com/flanksource/clicky/rpc"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

// The argument split itself is rpc.ToolExecutionRequest's (rpc/tool_input_ginkgo_test.go).
var _ = Describe("flag-backed MCP path parameters", func() {
	It("passes a flag-backed path id to the command as --id", func() {
		const resourceID = "resource-123"
		var receivedID string
		scan := &cobra.Command{
			Use:  "scan",
			Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				var err error
				receivedID, err = cmd.Flags().GetString("id")
				return err
			},
		}
		scan.Flags().String("id", "", "Resource ID")
		root, resource := &cobra.Command{Use: "app"}, &cobra.Command{Use: "resource"}
		root.AddCommand(resource)
		resource.AddCommand(scan)

		op, err := rpc.NewConverter(nil).ConvertCommand(scan)
		Expect(err).NotTo(HaveOccurred())
		Expect(op.Parameters).To(ContainElement(And(HaveField("Name", "id"), HaveField("In", "path"), HaveField("Positional", false))))

		config := DefaultConfig()
		config.Security.RequireConfirmation = false
		server := NewMCPServer(config, root)
		result, err := server.executeToolWithTaskManager(context.Background(), NewMcpTool(op), map[string]any{"id": resourceID})
		Expect(err).NotTo(HaveOccurred())
		Expect(result.IsError).To(BeFalse(), "%v", result.Content)
		Expect(receivedID).To(Equal(resourceID))
	})
})
