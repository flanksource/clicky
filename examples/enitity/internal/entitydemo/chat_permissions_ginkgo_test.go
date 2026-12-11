package entitydemo

import (
	"context"
	"strings"

	aitools "github.com/flanksource/captain/pkg/ai/tools"
	clickyaichat "github.com/flanksource/clicky/aichat"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("AI chat tool permissions", func() {
	It("runs stack reads without asking and asks before every stack write", func() {
		provider, err := clickyaichat.NewCobraToolProvider(clickyaichat.CobraToolProviderOptions{Root: NewCommand(CommandOptions{})})
		Expect(err).NotTo(HaveOccurred())
		set, err := provider.ToolSet(context.Background())
		Expect(err).NotTo(HaveOccurred())

		policies, err := aitools.ResolveToolPermissions(set.Definitions, aitools.ResolveOptions{
			Policy: provider.ToolPolicy(), Strategies: provider.Strategies(),
		})
		Expect(err).NotTo(HaveOccurred())

		stack := map[string]aitools.ToolPolicy{}
		for name, policy := range policies {
			if name == "stack" || strings.HasPrefix(name, "stack_") {
				stack[name] = policy
			}
		}
		Expect(stack).To(Equal(map[string]aitools.ToolPolicy{
			"stack":         aitools.ToolPolicyAllow,
			"stack_get":     aitools.ToolPolicyAllow,
			"stack_create":  aitools.ToolPolicyAsk,
			"stack_update":  aitools.ToolPolicyAsk,
			"stack_delete":  aitools.ToolPolicyAsk,
			"stack_restart": aitools.ToolPolicyAsk,
			"stack_pause":   aitools.ToolPolicyAsk,
			"stack_seed":    aitools.ToolPolicyAsk,
			"stack_summary": aitools.ToolPolicyAsk,
		}))
	})
})
