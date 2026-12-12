package mcp

import (
	"context"

	"github.com/flanksource/clicky/rpc"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

// MCP tool calls route a named positional ("pretty <file>") to args, as HTTP
// does; as a flag the command has none of, it would be silently skipped.
var _ = Describe("splitMCPArgs", func() {
	const dataFile = "orders.json"

	operation := &rpc.RPCOperation{Parameters: []rpc.RPCParameter{
		{Name: "file", Type: "string", In: "query", Positional: true},
		{Name: "schema", Type: "string", In: "query"},
	}}

	DescribeTable("delivers the positional as args and the rest as flags",
		func(args map[string]interface{}) {
			flags, posArgs, err := splitMCPArgs(operation, args)
			Expect(err).NotTo(HaveOccurred())

			Expect(posArgs).To(Equal([]string{dataFile}))
			Expect(flags).To(Equal(map[string]string{"schema": "s.yaml"}))
		},
		Entry("named positional", map[string]interface{}{"file": dataFile, "schema": "s.yaml"}),
		Entry("generic args array", map[string]interface{}{"args": []interface{}{dataFile}, "schema": "s.yaml"}),
	)

	It("keeps every non-args key a flag when the tool has no operation", func() {
		flags, posArgs, err := splitMCPArgs(nil, map[string]interface{}{"file": dataFile})
		Expect(err).NotTo(HaveOccurred())

		Expect(posArgs).To(BeEmpty())
		Expect(flags).To(Equal(map[string]string{"file": dataFile}))
	})

	It("encodes JSON-backed flag arguments as JSON", func() {
		op := &rpc.RPCOperation{Schema: rpc.Schema{Properties: map[string]rpc.Property{
			"vars":  {Type: "object"},
			"links": {Type: "array", Items: &rpc.Property{}},
			"raw":   {},
		}}}
		flags, _, err := splitMCPArgs(op, map[string]interface{}{
			"vars":  map[string]interface{}{"env": "prod"},
			"links": []interface{}{"a", "b"},
			"raw":   true,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(flags).To(Equal(map[string]string{"vars": `{"env":"prod"}`, "links": `["a","b"]`, "raw": "true"}))
	})
})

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
