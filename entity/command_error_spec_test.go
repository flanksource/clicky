package entity

import (
	"errors"
	"strings"

	"github.com/flanksource/commons/logger"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

var _ = Describe("command error reporting", func() {
	It("returns a plain error to the caller without logging a second copy", func() {
		var output strings.Builder
		DeferCleanup(logger.SetOutput, logger.GetOutput())
		logger.SetOutput(&output)
		root := &cobra.Command{Use: "app", SilenceUsage: true, SilenceErrors: true}
		failure := errors.New("prepare toolchains failed")
		AddNamedCommand("test", root, struct{}{}, func(struct{}) (string, error) {
			return "", failure
		})
		root.SetArgs([]string{"test"})
		Expect(root.Execute()).To(MatchError(failure))
		Expect(output.String()).NotTo(ContainSubstring(failure.Error()))
	})
})
