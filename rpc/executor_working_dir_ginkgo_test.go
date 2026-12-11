package rpc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/flanksource/clicky/entity"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

var _ = Describe("RPC working directory", func() {
	const dirFlag = "cwd"
	var root, command *cobra.Command
	var executor *CommandExecutor
	var operation *RPCOperation
	var workspace, sharedDir string

	BeforeEach(func() {
		workspace = GinkgoT().TempDir()
		root = &cobra.Command{Use: "app"}
		root.PersistentFlags().StringVar(&sharedDir, dirFlag, "", "Working directory")
		command = &cobra.Command{Use: "probe", RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprint(cmd.OutOrStdout(), entity.WorkingDirFromContext(cmd.Context()))
			return err
		}}
		root.AddCommand(command)
		operation = &RPCOperation{Command: NewCobraExecutableCommand(command)}
		executor = NewCommandExecutor(&RPCService{}, &ExecutorConfig{
			Enabled: true, WorkingDirFlag: dirFlag, WorkingDirRoot: workspace,
		})
	})

	It("satisfies a required working directory on Cobra's copy without changing the source flag", func() {
		Expect(root.MarkPersistentFlagRequired(dirFlag)).To(Succeed())
		Expect(root.PersistentFlags().Set(dirFlag, "host-directory")).To(Succeed())
		req := &ExecutionRequest{Flags: map[string]string{dirFlag: workspace}}
		data, _, err := executor.ExecuteCommand(operation, req)
		Expect(err).NotTo(HaveOccurred())
		Expect(data).To(Equal(workspace))
		Expect(sharedDir).To(Equal("host-directory"))
		Expect(root.PersistentFlags().Changed(dirFlag)).To(BeTrue())

		_, _, err = executor.ExecuteCommand(operation, &ExecutionRequest{})
		Expect(err).To(MatchError(`required flag(s) "cwd" not set`))
		Expect(sharedDir).To(Equal("host-directory"))
		Expect(root.PersistentFlags().Changed(dirFlag)).To(BeTrue())
	})

	It("keeps other Cobra requirements and accepts the directory through request flags", func() {
		command.Flags().String("label", "", "Label")
		Expect(command.MarkFlagRequired("label")).To(Succeed())
		_, _, err := executor.ExecuteCommand(operation, &ExecutionRequest{Flags: map[string]string{dirFlag: workspace}})
		Expect(err).To(MatchError(`required flag(s) "label" not set`))

		_, _, err = executor.ExecuteCommand(operation, &ExecutionRequest{Args: []string{"--cwd=" + workspace, "--label=probe"}})
		Expect(err).To(MatchError(ContainSubstring("working directory must be supplied as a request flag")))
		Expect(sharedDir).To(BeEmpty())
	})

	DescribeTable("includes the original directory flag in CLI metadata",
		func(structured bool, commandErr error) {
			dir := filepath.Join(workspace, "workspace $literal")
			Expect(os.Mkdir(dir, 0o700)).To(Succeed())
			if structured {
				operation.ContextDataFunc = func(ctx context.Context, flags map[string]string, _ []string) (any, error) {
					Expect(flags).NotTo(HaveKey(dirFlag))
					Expect(entity.WorkingDirFromContext(ctx)).To(Equal(dir))
					return nil, commandErr
				}
			} else if commandErr != nil {
				command.RunE = func(*cobra.Command, []string) error { return commandErr }
			}
			req := &ExecutionRequest{Flags: map[string]string{dirFlag: dir}}
			_, response, err := executor.ExecuteCommand(operation, req)
			if commandErr == nil {
				Expect(err).NotTo(HaveOccurred())
			} else {
				Expect(err).To(MatchError(commandErr))
			}
			Expect(response.CLI).To(Equal(`clicky probe --cwd="` + workspace + string(filepath.Separator) + `workspace \$literal"`))
			Expect(req.Flags).To(Equal(map[string]string{dirFlag: dir}))
		},
		Entry("for a Cobra success", false, nil),
		Entry("for a Cobra failure", false, errors.New("probe failed")),
		Entry("for a context-aware success", true, nil),
		Entry("for a context-aware failure", true, errors.New("probe failed")),
	)
})
