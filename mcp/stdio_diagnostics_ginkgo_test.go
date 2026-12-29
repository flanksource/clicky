package mcp

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/flanksource/clicky/rpc"
	"github.com/flanksource/clicky/task"
	flanksourceContext "github.com/flanksource/commons/context"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

var _ = Describe("stdio task diagnostics", func() {
	It("keeps nested task diagnostics off protocol stdout and retains command output and failure", func(ctx SpecContext) {
		DeferCleanup(task.SetNoRender, task.IsNoRender())
		task.SetNoRender(true)
		config := DefaultConfig()
		config.Security.RequireConfirmation = false
		server := NewMCPServer(config, &cobra.Command{Use: "app"})
		cmd := &cobra.Command{Use: "probe", RunE: func(c *cobra.Command, _ []string) error {
			child := task.StartTask("nested", func(_ flanksourceContext.Context, t *task.Task) (string, error) {
				t.Warnf("nested warning")
				t.Errorf("nested error")
				return "", nil
			})
			if _, err := child.GetResult(); err != nil {
				return err
			}
			c.Print("payload")
			c.PrintErr("details")
			return errors.New("command failed")
		}}
		server.registry.tools["probe"] = &ToolDefinition{Name: "probe", Command: rpc.NewCobraExecutableCommand(cmd)}
		input := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"probe","arguments":{}}}`)
		var protocol, diagnostics strings.Builder
		Expect(server.startStdioServer(ctx, stdioStreams{input, &protocol, &diagnostics})).To(Succeed())
		var response struct {
			Result ToolCallResult `json:"result"`
		}
		Expect(json.Unmarshal([]byte(protocol.String()), &response)).To(Succeed())
		Expect(diagnostics.String()).To(And(ContainSubstring("nested warning"), ContainSubstring("nested error")))
		Expect(response.Result.IsError).To(BeTrue())
		Expect(response.Result.Content).To(Equal([]ContentBlock{{Type: "text", Text: "payload"}, {Type: "text", Text: "Error: details\ncommand failed"}}))
	})
})
