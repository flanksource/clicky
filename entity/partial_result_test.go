package entity

import (
	"context"
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

// rendered runs a command line and returns what it printed and its error.
func rendered(args ...string) ([]any, error) {
	GinkgoHelper()
	var results []any
	render := RenderResult
	RenderResult = func(_ context.Context, result any) error {
		results = append(results, result)
		return nil
	}
	defer func() { RenderResult = render }()

	root := &cobra.Command{Use: "test", SilenceErrors: true, SilenceUsage: true}
	GenerateCLI(root)
	root.SetArgs(args)
	err := root.Execute()
	return results, err
}

// An action that got part of the way returns what it has with its error. HTTP callers
// get both, and so must someone at a terminal.
var _ = Describe("an action that fails with a partial result", Ordered, func() {
	incomplete := errors.New("incomplete")

	BeforeAll(func() {
		NewEntity[primaryActionItem, struct{}, primaryActionItem]("partial-result-spec").
			WithPrimaryAction(PrimaryActionWithContext(primaryActionOptions{}, func(context.Context, primaryActionOptions) (primaryActionItem, error) {
				return primaryActionItem{ID: "from-primary"}, incomplete
			})).
			WithAction(TypedActionWithContext("sweep", primaryActionOptions{}, func(_ context.Context, _ string, opts primaryActionOptions) (primaryActionItem, error) {
				if opts.Profile == "none" {
					return primaryActionItem{}, incomplete
				}
				return primaryActionItem{ID: "from-action"}, incomplete
			}).WithOptionalID()).
			Register()
	})

	It("prints the result of an action and still fails", func() {
		output, err := rendered("partial-result-spec", "sweep")
		Expect(err).To(MatchError(incomplete))
		Expect(output).To(ConsistOf(primaryActionItem{ID: "from-action"}))
	})

	It("does so for a primary action", func() {
		output, err := rendered("partial-result-spec")
		Expect(err).To(MatchError(incomplete))
		Expect(output).To(ConsistOf(primaryActionItem{ID: "from-primary"}))
	})

	It("prints nothing when there is no result", func() {
		output, err := rendered("partial-result-spec", "sweep", "--profile", "none")
		Expect(err).To(MatchError(incomplete))
		Expect(output).To(BeEmpty())
	})
})
