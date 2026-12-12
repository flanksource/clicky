package entity

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

var _ = Describe("deferred subcommands across several roots", func() {
	BeforeEach(func() {
		clearPendingSubCommands := func() {
			pendingSubCommandsMu.Lock()
			pendingSubCommands = nil
			pendingSubCommandsMu.Unlock()
		}
		clearPendingSubCommands()
		DeferCleanup(clearPendingSubCommands)
	})

	It("builds a RegisterSubCommandFn child into every root GenerateCLI mounts into", func() {
		RegisterSubCommandFn("tools/roots-spec", func(parent *cobra.Command) {
			parent.AddCommand(&cobra.Command{Use: "probe", Run: func(*cobra.Command, []string) {}})
		})
		first, second := &cobra.Command{Use: "first"}, &cobra.Command{Use: "second"}
		GenerateCLI(first)
		GenerateCLI(second)

		var probes []*cobra.Command
		for _, root := range []*cobra.Command{first, second} {
			probe, _, err := root.Find([]string{"tools", "roots-spec", "probe"})
			Expect(err).NotTo(HaveOccurred())
			Expect(probe.Root()).To(BeIdenticalTo(root))
			probes = append(probes, probe)
		}
		Expect(probes[0]).NotTo(BeIdenticalTo(probes[1]))
	})

	It("makes a RegisterSubCommand instance under an entity an action unless it is Plain", func() {
		resetEntityRegistry(GinkgoT())
		DeferCleanup(resetEntityRegistry, GinkgoT())
		RegisterEntity(Entity[nestedTestEntity, nestedTestOpts, nestedTestEntity]{
			Name: "plain-spec",
			List: func(nestedTestOpts) ([]nestedTestEntity, error) { return nil, nil },
		})
		plain := &cobra.Command{Use: "plain"}
		nested := &cobra.Command{Use: "nested"}
		plain.AddCommand(nested)
		action := &cobra.Command{Use: "action"}
		RegisterSubCommand("plain-spec", plain, SubCommandOptions{Plain: true})
		RegisterSubCommand("plain-spec", action)
		root := &cobra.Command{Use: "root"}
		GenerateCLI(root)

		entityOf := func(name string) string {
			cmd, _, err := root.Find([]string{"plain-spec", name})
			Expect(err).NotTo(HaveOccurred())
			Expect(cmd.Name()).To(Equal(name))
			if meta := GetCommandOpenAPIMeta(cmd); meta != nil {
				return meta.Entity
			}
			return ""
		}
		Expect(entityOf("plain")).To(BeEmpty())
		Expect(entityOf("action")).To(Equal("plain-spec"))
		Expect([]bool{IsLocalOnly(plain), IsLocalOnly(nested), IsLocalOnly(action)}).To(Equal([]bool{true, true, false}))
	})

	It("keeps only newly added subtrees local when a Plain builder extends an existing group", func() {
		root := &cobra.Command{Use: "root"}
		parent := &cobra.Command{Use: "tools"}
		group := &cobra.Command{Use: "group"}
		existing := &cobra.Command{Use: "existing"}
		plain := &cobra.Command{Use: "plain"}
		nested := &cobra.Command{Use: "nested"}
		plain.AddCommand(nested)
		group.AddCommand(existing)
		parent.AddCommand(group)
		root.AddCommand(parent)

		RegisterSubCommandFn("tools", func(*cobra.Command) {
			group.AddCommand(plain)
		}, SubCommandOptions{Plain: true})
		GenerateCLI(root)

		Expect([]bool{IsLocalOnly(parent), IsLocalOnly(group), IsLocalOnly(existing), IsLocalOnly(plain), IsLocalOnly(nested)}).
			To(Equal([]bool{false, false, false, true, true}))
	})

	It("refuses to mount one RegisterSubCommand instance under a second root, naming it", func() {
		RegisterSubCommand("roots-spec", &cobra.Command{Use: "single"})
		GenerateCLI(&cobra.Command{Use: "first"})

		Expect(func() { GenerateCLI(&cobra.Command{Use: "second"}) }).To(PanicWith(And(
			ContainSubstring(`"single"`),
			ContainSubstring("first roots-spec"),
			ContainSubstring("RegisterSubCommandFn"),
		)))
	})
})
