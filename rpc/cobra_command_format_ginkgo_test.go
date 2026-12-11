package rpc

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/flanksource/clicky"
	"github.com/flanksource/clicky/entity"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

var _ = Describe("a cobra command executed for a request", func() {
	type target struct {
		Name  string `json:"name"`
		State string `json:"state"`
	}
	targets := []target{{Name: "orders-0", State: "deployed"}, {Name: "orders-1", State: "failed"}}

	// printTargets prints in the format of the request the command serves.
	printTargets := func(cmd *cobra.Command, _ []string) error {
		output, err := clicky.Format(targets, clicky.FormatOptions{Context: cmd.Context()})
		if err != nil {
			return err
		}
		_, err = fmt.Fprint(cmd.OutOrStdout(), output)
		return err
	}
	// underFormatFlags puts command under a root that binds clicky's format flags.
	underFormatFlags := func(command *cobra.Command) *cobra.Command {
		root := &cobra.Command{Use: "app"}
		clicky.BindAllFlags(root.PersistentFlags(), "format")
		root.AddCommand(command)
		return command
	}
	asJSON := entity.ExecuteOptions{Flags: map[string]string{"format": "json"}}

	BeforeEach(func() {
		saved := *clicky.Flags
		DeferCleanup(func() { *clicky.Flags = saved; clicky.UseFormatter(saved.FormatOptions) })
		// What a server process holds after its own start-up: no format chosen.
		clicky.UseFormatter(clicky.FormatOptions{NoColor: true})
	})

	It("prints in the format the request asks for", func() {
		list := underFormatFlags(&cobra.Command{Use: "list", RunE: printTargets})
		stdout, _, err := NewCobraExecutableCommand(list).Execute(context.Background(), asJSON)
		Expect(err).NotTo(HaveOccurred())
		var printed []target
		Expect(json.Unmarshal([]byte(stdout), &printed)).To(Succeed(), stdout)
		Expect(printed).To(Equal(targets))
	})

	It("leaves the process format as it was while the request runs", func() {
		processDefault, err := clicky.Format(targets)
		Expect(err).NotTo(HaveOccurred())
		var duringRequest string
		list := underFormatFlags(&cobra.Command{Use: "list", RunE: func(cmd *cobra.Command, args []string) error {
			// Anything else the process formats meanwhile carries no request.
			var err error
			if duringRequest, err = clicky.Format(targets); err != nil {
				return err
			}
			return printTargets(cmd, args)
		}})
		stdout, _, err := NewCobraExecutableCommand(list).Execute(context.Background(), asJSON)
		Expect(err).NotTo(HaveOccurred())
		Expect(json.Valid([]byte(stdout))).To(BeTrue(), stdout)
		Expect(duringRequest).To(Equal(processDefault))
	})

	It("does not carry one request's format into the next", func() {
		command := NewCobraExecutableCommand(underFormatFlags(&cobra.Command{Use: "list", RunE: printTargets}))
		_, _, err := command.Execute(context.Background(), asJSON)
		Expect(err).NotTo(HaveOccurred())

		stdout, _, err := command.Execute(context.Background(), entity.ExecuteOptions{})
		Expect(err).NotTo(HaveOccurred())
		processDefault, err := clicky.Format(targets)
		Expect(err).NotTo(HaveOccurred())
		Expect(stdout).To(Equal(processDefault))
		Expect(stdout).To(And(ContainSubstring("orders-0"), ContainSubstring("orders-1")))
	})

	It("uses the process format for a command that does not bind clicky's format flags", func() {
		clicky.UseFormatter(clicky.FormatOptions{Format: "json"})
		clicky.Flags.Format = "yaml"
		stdout, _, err := NewCobraExecutableCommand(&cobra.Command{Use: "plain", RunE: printTargets}).Execute(context.Background(), entity.ExecuteOptions{})
		Expect(err).NotTo(HaveOccurred())
		var printed []target
		Expect(json.Unmarshal([]byte(stdout), &printed)).To(Succeed(), stdout)
		Expect(printed).To(Equal(targets))
	})

	It("runs with a root flag the request sets, then puts the process's value back", func() {
		const processRegion, requestRegion = "eu-west", "us-east"
		var region string
		root := &cobra.Command{Use: "app"}
		root.PersistentFlags().StringVar(&region, "region", "", "Region")
		// What the process's own start-up parse left: `app --region eu-west serve`.
		Expect(root.PersistentFlags().Set("region", processRegion)).To(Succeed())
		var seen string
		show := &cobra.Command{Use: "show", RunE: func(*cobra.Command, []string) error { seen = region; return nil }}
		root.AddCommand(show)

		_, _, err := NewCobraExecutableCommand(show).Execute(context.Background(), entity.ExecuteOptions{Flags: map[string]string{"region": requestRegion}})
		Expect(err).NotTo(HaveOccurred())
		Expect([]any{seen, region, root.PersistentFlags().Lookup("region").Changed}).To(Equal([]any{requestRegion, processRegion, true}))
	})

	It("lets an explicit option override the request's format", func() {
		list := underFormatFlags(&cobra.Command{Use: "list", RunE: func(cmd *cobra.Command, _ []string) error {
			output, err := clicky.FormatWithContext(cmd, targets, clicky.FormatOptions{Format: "yaml"})
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), output)
			return err
		}})
		stdout, _, err := NewCobraExecutableCommand(list).Execute(context.Background(), asJSON)
		Expect(err).NotTo(HaveOccurred())
		Expect(stdout).To(And(ContainSubstring("name: orders-0"), ContainSubstring("state: failed")))
	})
})
