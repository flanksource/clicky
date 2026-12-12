package aichat_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/flanksource/captain/pkg/api"
	"github.com/flanksource/clicky"
	clickyaichat "github.com/flanksource/clicky/aichat"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

type cwdProbeOptions struct {
	Label string `flag:"label" help:"Caller label"`
}

// cwdTools builds a tool set over a root whose persistent --cwd is bound to a
// package-style variable, the way gavel declares it.
func cwdTools(globalCwd *string, workspace string) map[string]api.ToolHandler {
	root := &cobra.Command{Use: "app"}
	root.PersistentFlags().StringVar(globalCwd, "cwd", "", "Working directory")
	clicky.AddNamedCommandWithContext("probe", root, cwdProbeOptions{}, func(ctx context.Context, opts cwdProbeOptions) (any, error) {
		return map[string]any{"label": opts.Label, "cwd": clicky.WorkingDirFromContext(ctx)}, nil
	})
	clicky.AddNamedCommand("legacy", root, cwdProbeOptions{}, func(opts cwdProbeOptions) (any, error) {
		return opts.Label, nil
	})
	root.AddCommand(&cobra.Command{Use: "plain", RunE: func(cmd *cobra.Command, _ []string) error {
		encoded, err := json.Marshal(map[string]string{"cwd": clicky.WorkingDirFromContext(cmd.Context()), "global": *globalCwd})
		if err != nil {
			return err
		}
		_, err = cmd.OutOrStdout().Write(encoded)
		return err
	}})
	provider, err := clickyaichat.NewCobraToolProvider(clickyaichat.CobraToolProviderOptions{
		Root: root, WorkingDirFlag: "cwd", WorkingDirRoot: workspace,
	})
	Expect(err).NotTo(HaveOccurred())
	set, err := provider.ToolSet(context.Background())
	Expect(err).NotTo(HaveOccurred())
	handlers := map[string]api.ToolHandler{}
	for _, definition := range set.Definitions {
		Expect(definition.InputSchema["properties"]).To(HaveKey("cwd"), definition.Name)
		handlers[definition.Name] = definition.Handler
	}
	return handlers
}

var _ = Describe("CobraToolProvider per-call working directory", func() {
	It("runs concurrent calls each in the directory their own arguments pin, leaving the root's flag variable at its startup value", func() {
		var globalCwd string
		workspace := GinkgoT().TempDir()
		handlers := cwdTools(&globalCwd, workspace)
		// What `app --cwd <dir> serve` leaves in the root's flag variable.
		startupCwd := workspace
		globalCwd = startupCwd
		dirs := []string{filepath.Join(workspace, "first"), filepath.Join(workspace, "second")}
		for _, dir := range dirs {
			Expect(os.Mkdir(dir, 0o700)).To(Succeed())
		}

		const calls = 16
		probes := make([]any, calls)
		plains := make([]any, calls)
		var wg sync.WaitGroup
		for i := range calls {
			wg.Add(1)
			go func(i int) {
				defer GinkgoRecover()
				defer wg.Done()
				dir := dirs[i%2]
				var err error
				probes[i], err = handlers["probe"](context.Background(), map[string]any{"label": fmt.Sprint(i), "cwd": dir})
				Expect(err).NotTo(HaveOccurred())
				plains[i], err = handlers["plain"](context.Background(), map[string]any{"cwd": dir})
				Expect(err).NotTo(HaveOccurred())
			}(i)
		}
		wg.Wait()

		for i := range calls {
			dir := dirs[i%2]
			Expect(probes[i]).To(Equal(map[string]any{"label": fmt.Sprint(i), "cwd": dir}))
			Expect(plains[i]).To(Equal(map[string]any{"cwd": dir, "global": startupCwd}))
		}
		Expect(globalCwd).To(Equal(startupCwd))
	})

	It("refuses a relative working directory", func() {
		var globalCwd string
		_, err := cwdTools(&globalCwd, GinkgoT().TempDir())["probe"](context.Background(), map[string]any{"cwd": "relative/dir"})
		Expect(err).To(MatchError(ContainSubstring("must be an absolute path")))
	})

	It("refuses a working directory outside the configured root", func() {
		var globalCwd string
		_, err := cwdTools(&globalCwd, GinkgoT().TempDir())["probe"](context.Background(), map[string]any{"cwd": GinkgoT().TempDir()})
		Expect(err).To(MatchError(ContainSubstring("outside the working directory root")))
	})

	// An entity operation addresses a resource, not a checkout: its answer must
	// not depend on a directory the model picks. Plain commands keep the input.
	It("offers no working directory to entity operations and refuses one sent anyway", func(ctx SpecContext) {
		const entityName = "cwd-entity-spec"
		clicky.NewEntity[toolTodo, struct{}, any](entityName).
			List(func(struct{}) ([]toolTodo, error) { return nil, nil }).
			WithAction(clicky.ActionWithContext("sync", func(context.Context, string, map[string]string) (any, error) {
				return "synced", nil
			}).WithOptionalID()).
			Register()
		root := &cobra.Command{Use: "app"}
		root.PersistentFlags().String("cwd", "", "Working directory")
		root.AddCommand(&cobra.Command{Use: "plain", RunE: func(*cobra.Command, []string) error { return nil }})
		clicky.GenerateCLI(root)
		workspace := GinkgoT().TempDir()
		provider, err := clickyaichat.NewCobraToolProvider(clickyaichat.CobraToolProviderOptions{
			Root: root, WorkingDirFlag: "cwd", WorkingDirRoot: workspace,
		})
		Expect(err).NotTo(HaveOccurred())
		set, err := provider.ToolSet(ctx)
		Expect(err).NotTo(HaveOccurred())
		tools := map[string]api.ToolDefinition{}
		for _, definition := range set.Definitions {
			tools[definition.Name] = definition
		}

		Expect(tools[entityName+"_sync"].InputSchema["properties"]).NotTo(HaveKey("cwd"))
		Expect(tools["plain"].InputSchema["properties"]).To(HaveKey("cwd"))
		_, err = tools[entityName+"_sync"].Handler(ctx, map[string]any{"cwd": workspace})
		Expect(err).To(MatchError(ContainSubstring("entity operation")))
		Expect(tools[entityName+"_sync"].Handler(ctx, map[string]any{})).To(Equal("synced"))
	})

	It("refuses to pin a directory on a command whose function takes no context", func() {
		var globalCwd string
		workspace := GinkgoT().TempDir()
		_, err := cwdTools(&globalCwd, workspace)["legacy"](context.Background(), map[string]any{"cwd": workspace})
		Expect(err).To(MatchError(ContainSubstring("takes no context")))
	})
})
