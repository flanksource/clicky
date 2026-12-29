package rpc

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"

	"github.com/flanksource/clicky/entity"
	"github.com/flanksource/clicky/flags"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

var _ = Describe("nullable JSON request flags", func() {
	type actor struct {
		ID string `json:"id"`
	}
	type options struct {
		Assignee *actor `flag:"assignee"`
	}

	DescribeTable("preserves assignment values through HTTP extraction and both flag execution paths",
		func(body string, want *actor, wantPresent bool) {
			fields, err := flags.ParseStructFields(reflect.TypeFor[options]())
			Expect(err).NotTo(HaveOccurred())
			var cli options
			command := &cobra.Command{Use: "assign"}
			bound := flags.BindFlag(command, fields[0])
			command.RunE = func(*cobra.Command, []string) error {
				return flags.AssignFieldValue(reflect.ValueOf(&cli).Elem(), bound, nil, false)
			}
			operation, err := NewConverter(nil).ConvertCommand(command)
			Expect(err).NotTo(HaveOccurred())
			executor := NewCommandExecutor(&RPCService{Operations: []RPCOperation{*operation}}, &ExecutorConfig{Enabled: true})
			httpRequest := httptest.NewRequest(http.MethodPost, operation.Path, strings.NewReader(body))
			httpRequest.Header.Set("Content-Type", "application/json")

			request, err := executor.ExtractRequestFromHTTP(httpRequest, operation)
			Expect(err).NotTo(HaveOccurred())
			_, present := request.Flags["assignee"]
			Expect(present).To(Equal(wantPresent))

			var decoded options
			Expect(flags.PopulateFromRequest(reflect.ValueOf(&decoded).Elem(), fields, request.Flags, nil)).To(Succeed())
			Expect(decoded).To(Equal(options{Assignee: want}))

			_, response, err := executor.ExecuteCommand(operation, request)
			Expect(err).NotTo(HaveOccurred())
			Expect(response.Success).To(BeTrue())
			Expect(cli).To(Equal(decoded))
			Expect(bound.Explicit()).To(BeFalse())
		},
		Entry("explicit null clears the assignee", `{"assignee":null}`, nil, true),
		Entry("nested null clears the assignee", `{"flags":{"assignee":null}}`, nil, true),
		Entry("an actor is assigned", `{"assignee":{"id":"reviewer"}}`, &actor{ID: "reviewer"}, true),
		Entry("an omitted assignee stays absent", `{}`, nil, false),
	)

	It("delivers explicit false and JSON to AddCommand only on the supplying call", func() {
		type assignOptions struct {
			Notify   *bool  `flag:"notify"`
			Assignee *actor `flag:"assignee"`
		}
		var calls []assignOptions
		cmd := entity.AddCommand(&cobra.Command{Use: "app"}, assignOptions{}, func(opts assignOptions) (string, error) {
			calls = append(calls, opts)
			return "ok", nil
		})
		cmd.Flags().Lookup("notify").Changed = true
		exec := NewCobraExecutableCommand(cmd)
		for _, values := range []map[string]string{{"notify": "false", "assignee": `{"id":"reviewer"}`}, nil} {
			_, _, err := exec.Execute(GinkgoT().Context(), entity.ExecuteOptions{Flags: values})
			Expect(err).NotTo(HaveOccurred())
			Expect(cmd.Flags().Changed("notify")).To(BeTrue())
			Expect(cmd.Flags().Changed("assignee")).To(BeFalse())
		}
		Expect(calls).To(Equal([]assignOptions{{Notify: new(bool), Assignee: &actor{ID: "reviewer"}}, {}}))
	})

	It("mirrors local and inherited flags through validation and restores them on either exit", func() {
		root := &cobra.Command{Use: "app"}
		notify := root.PersistentFlags().Bool("notify", true, "send notifications")
		cmd := &cobra.Command{Use: "assign"}
		root.AddCommand(cmd)
		cmd.Flags().Bool("preview", false, "preview changes")
		var seen [][]bool
		record := func() {
			seen = append(seen, []bool{cmd.Flags().Changed("preview"), cmd.Flags().Changed("notify"), *notify})
		}
		cmd.Args = func(c *cobra.Command, args []string) error {
			record()
			return cobra.NoArgs(c, args)
		}
		cmd.Run = func(*cobra.Command, []string) { record() }
		exec := NewCobraExecutableCommand(cmd)
		for _, args := range [][]string{{"unexpected"}, nil} {
			_, _, err := exec.Execute(GinkgoT().Context(), entity.ExecuteOptions{
				Args: args, Flags: map[string]string{"preview": "false", "notify": "false"},
			})
			if len(args) > 0 {
				Expect(err).To(MatchError(ContainSubstring("unexpected")))
			} else {
				Expect(err).NotTo(HaveOccurred())
			}
			record()
		}
		request, host := []bool{true, true, false}, []bool{false, false, true}
		Expect(seen).To(Equal([][]bool{request, host, request, request, host}))
	})

	It("ignores a rejected format override but rejects the same request flag", func() {
		var ran bool
		cmd := &cobra.Command{Use: "report", Run: func(*cobra.Command, []string) { ran = true }}
		cmd.Flags().Int("format", 1, "format number")
		exec := NewCobraExecutableCommand(cmd)
		values := map[string]string{"format": "markdown"}
		_, _, err := exec.Execute(GinkgoT().Context(), entity.ExecuteOptions{FormatOverrides: values})
		Expect(err).NotTo(HaveOccurred())
		Expect(ran).To(BeTrue())
		ran = false
		_, _, err = exec.Execute(GinkgoT().Context(), entity.ExecuteOptions{Flags: values})
		Expect(err).To(MatchError(ContainSubstring("invalid value for flag format")))
		Expect(ran).To(BeFalse())
	})
})
