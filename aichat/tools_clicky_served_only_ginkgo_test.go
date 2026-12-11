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

type servedOnlyRestartOptions struct {
	Reason string `flag:"reason" help:"Why the monitor restarts"`
}

func (servedOnlyRestartOptions) ClickyActionFlags() {}

var _ = Describe("served-only entity tools", func() {
	It("offers a served-only typed action as a tool while leaving a plain hidden command out", func(ctx SpecContext) {
		const entityName = "tool-served-only-spec"
		var restarted string
		clicky.RegisterEntity(clicky.Entity[toolTodo, toolTodoListOptions, toolTodo]{
			Name:       entityName,
			ServedOnly: true,
			List:       func(toolTodoListOptions) ([]toolTodo, error) { return nil, nil },
			Actions: []clicky.EntityAction{
				clicky.TypedActionWithContext("restart", servedOnlyRestartOptions{}, func(_ context.Context, id string, opts servedOnlyRestartOptions) (toolTodo, error) {
					restarted = id + ":" + opts.Reason
					return toolTodo{ID: id}, nil
				}),
			},
		})
		root := &cobra.Command{Use: "example"}
		root.AddCommand(&cobra.Command{Use: "internal", Hidden: true, Run: func(*cobra.Command, []string) {}})
		clicky.GenerateCLI(root)
		clicky.RefuseServedOnlyCommands(root)

		provider, err := clickyaichat.NewCobraToolProvider(clickyaichat.CobraToolProviderOptions{Root: root})
		Expect(err).NotTo(HaveOccurred())
		set, err := provider.ToolSet(ctx)
		Expect(err).NotTo(HaveOccurred())
		handlers := map[string]api.ToolHandler{}
		for _, definition := range set.Definitions {
			handlers[definition.Name] = definition.Handler
		}
		Expect(handlers).To(HaveKey(entityName + "_restart"))
		Expect(handlers).NotTo(HaveKey("internal"))

		_, err = handlers[entityName+"_restart"](ctx, map[string]any{"id": "monitor-1", "reason": "stuck"})
		Expect(err).NotTo(HaveOccurred())
		Expect(restarted).To(Equal("monitor-1:stuck"))
	})
})
