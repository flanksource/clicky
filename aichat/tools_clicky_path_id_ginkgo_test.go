package aichat_test

import (
	clickyaichat "github.com/flanksource/clicky/aichat"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

// A command that takes its id as a flag (`resource scan --id`) still gets an
// {id} path segment over HTTP. A tool call has no path, so the id must reach the
// command as the flag it declares, exactly as MCP delivers it.
var _ = Describe("flag-backed path ids as chat tools", func() {
	It("delivers the id to the command as --id", func(ctx SpecContext) {
		const resourceID = "resource-123"
		receivedID := "unset"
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

		provider, err := clickyaichat.NewCobraToolProvider(clickyaichat.CobraToolProviderOptions{Root: root})
		Expect(err).NotTo(HaveOccurred())
		set, err := provider.ToolSet(ctx)
		Expect(err).NotTo(HaveOccurred())
		for _, definition := range set.Definitions {
			if definition.Name != "resource_scan" {
				continue
			}
			_, err = definition.Handler(ctx, map[string]any{"id": resourceID})
			Expect(err).NotTo(HaveOccurred())
			Expect(receivedID).To(Equal(resourceID))
			return
		}
		Fail("no resource_scan tool")
	})
})
