package mcp

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

var _ = Describe("MCP tool registry", func() {
	It("refuses two commands that resolve to the same tool name, naming both", func() {
		const first, second = "first status", "second status"
		root := &cobra.Command{Use: "app"}
		for _, short := range []string{first, second} {
			root.AddCommand(&cobra.Command{Use: "status", Short: short, Run: func(*cobra.Command, []string) {}})
		}
		config := DefaultConfig()
		config.Tools.AutoExpose = true

		err := NewToolRegistry(config).RegisterCommandTree(root)

		Expect(err).To(MatchError(And(
			ContainSubstring(`duplicate MCP tool name "status"`),
			ContainSubstring(first),
			ContainSubstring(second),
		)))
	})
})
