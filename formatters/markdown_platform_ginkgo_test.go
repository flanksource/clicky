package formatters

import (
	"github.com/flanksource/clicky/api"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/pflag"
)

var _ = Describe("Markdown platform selection", func() {
	It("retains the platform when merging structured output defaults", func() {
		for _, opts := range []FormatOptions{{JSON: true}, {CSV: true}, {YAML: true}} {
			opts.MarkdownPlatform = api.MarkdownPlatformGitHub
			Expect(MergeOptions(opts).MarkdownPlatform).To(Equal(api.MarkdownPlatformGitHub))
		}
	})
	It("propagates the selected platform through format options", func() {
		flags := pflag.NewFlagSet("review", pflag.ContinueOnError)
		var opts FormatOptions
		BindPFlags(flags, &opts)
		Expect(flags.Parse([]string{"--markdown", "--markdown-platform=github"})).To(Succeed())
		result, err := NewFormatManager().FormatWithOptions(MergeOptions(opts), api.Badge("Verified", "bg-green-100"))
		Expect(err).NotTo(HaveOccurred())
		Expect(result).To(Equal("**Verified**"))
		Expect(flags.Parse([]string{"--markdown-platform=unknown"})).To(HaveOccurred())
	})
})
