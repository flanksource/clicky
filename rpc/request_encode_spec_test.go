package rpc

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"

	"github.com/flanksource/clicky/entity"
)

type encodeGetOpts struct {
	ID      string `args:"true" required:"true" help:"Policy id"`
	Verbose bool   `flag:"verbose" help:"Include detail"`
}

func (encodeGetOpts) GetName() string { return "get <id>" }

type encodeActionOpts struct {
	ID    string   `args:"true" required:"true" help:"Policy id"`
	Tags  []string `flag:"tags" help:"Tags"`
	Limit int      `flag:"limit" default:"10" help:"Limit"`
	Note  string   `flag:"note" help:"Note"`
}

func (encodeActionOpts) GetName() string { return "recalculate <id>" }

type encodeListOpts struct {
	Names  []string `args:"true" help:"Names"`
	Status string   `flag:"status" help:"Status"`
}

func (encodeListOpts) GetName() string { return "list" }

type encodeUploadOpts struct {
	Plans  []string `args:"true" file:"true" required:"true" help:"Plan files"`
	Config string   `flag:"config" file:"true" help:"Config file"`
	Note   string   `flag:"note" help:"Note"`
}

func (encodeUploadOpts) GetName() string { return "upload" }

var _ = Describe("EncodeRequest", func() {
	var root, policy *cobra.Command
	var executor *CommandExecutor

	BeforeEach(func() {
		root = &cobra.Command{Use: "app"}
		policy = &cobra.Command{Use: "policy"}
		root.AddCommand(policy)
		entity.AddNamedCommand("get", policy, encodeGetOpts{}, func(encodeGetOpts) (string, error) { return "", nil })
		entity.AddNamedCommand("recalculate", policy, encodeActionOpts{}, func(encodeActionOpts) (string, error) { return "", nil })
		entity.AddNamedCommand("list", policy, encodeListOpts{}, func(encodeListOpts) (string, error) { return "", nil })
		entity.AddNamedCommand("upload", policy, encodeUploadOpts{}, func(encodeUploadOpts) (string, error) { return "", nil })
		copyCmd := &cobra.Command{Use: "copy", Args: cobra.RangeArgs(1, 2), RunE: func(*cobra.Command, []string) error { return nil }}
		copyCmd.Flags().Bool("force", false, "Overwrite")
		copyCmd.Flags().String("hidden-knob", "", "Internal")
		Expect(copyCmd.Flags().MarkHidden("hidden-knob")).To(Succeed())
		root.AddCommand(copyCmd)
		root.PersistentFlags().String("format", "pretty", "Output format")

		service, err := NewConverter(DefaultConfig()).ConvertCommandTree(root)
		Expect(err).NotTo(HaveOccurred())
		executor = NewCommandExecutor(service, &ExecutorConfig{Enabled: true, PathPrefix: "/api/v1"})
	})

	encode := func(argv ...string) (*EncodedRequest, *cobra.Command, []string, error) {
		cmd, rest, err := root.Find(argv)
		Expect(err).NotTo(HaveOccurred())
		Expect(cmd.ParseFlags(rest)).To(Succeed())
		args := cmd.Flags().Args()
		op, err := NewConverter(DefaultConfig()).ConvertCommand(cmd)
		Expect(err).NotTo(HaveOccurred())
		encoded, err := EncodeRequest(op, cmd, args)
		return encoded, cmd, args, err
	}

	DescribeTable("round-trips through ExtractRequestFromHTTP to the flags and args cobra parsed",
		func(argv []string, method, path string, flags map[string]string, args []string) {
			encoded, _, parsedArgs, err := encode(argv...)
			Expect(err).NotTo(HaveOccurred())
			Expect(parsedArgs).To(Equal(args))
			Expect(encoded.Method).To(Equal(method))

			req, err := encoded.HTTPRequest(context.Background(), "http://server.example")
			Expect(err).NotTo(HaveOccurred())
			Expect(req.URL.EscapedPath()).To(Equal(path))

			op := executor.FindOperation(req.Method, req.URL.EscapedPath())
			Expect(op).NotTo(BeNil(), "server resolves %s %s", req.Method, req.URL.EscapedPath())
			decoded, err := executor.ExtractRequestFromHTTP(req, op)
			Expect(err).NotTo(HaveOccurred())
			Expect(decoded.Flags).To(Equal(flags))
			Expect(decoded.Args).To(Equal(args))
		},
		Entry("GET with a path id and a bool flag",
			[]string{"policy", "get", "P 1", "--verbose"}, "GET", "/api/v1/policy/P%201",
			map[string]string{"id": "P 1", "verbose": "true"}, []string{"P 1"}),
		Entry("POST action with a repeated slice flag, an int and a string holding a comma",
			[]string{"policy", "recalculate", "P1", "--tags", "a", "--tags", "b,c", "--limit", "5", "--note", "x, y"},
			"POST", "/api/v1/policy/P1/recalculate",
			map[string]string{"id": "P1", "tags": "a,b,c", "limit": "5", "note": "x, y"}, []string{"P1"}),
		Entry("unchanged flags stay off the wire so server defaults apply",
			[]string{"policy", "recalculate", "P1"}, "POST", "/api/v1/policy/P1/recalculate",
			map[string]string{"id": "P1"}, []string{"P1"}),
		Entry("GET list with repeated positional names and a flag",
			[]string{"policy", "list", "alpha", "beta", "--status", "active"}, "GET", "/api/v1/policy",
			map[string]string{"status": "active"}, []string{"alpha", "beta"}),
		Entry("raw cobra command posts positional args that contain commas",
			[]string{"copy", "a,b", "c", "--force"}, "POST", "/api/v1/copy",
			map[string]string{"force": "true"}, []string{"a,b", "c"}),
	)

	It("refuses a changed flag the operation does not publish", func() {
		_, _, _, err := encode("copy", "a", "--hidden-knob", "x")
		Expect(err).To(MatchError(ContainSubstring("--hidden-knob cannot be sent to the server")))
	})

	It("refuses a query positional the server would split on its comma", func() {
		_, _, _, err := encode("policy", "list", "a,b")
		Expect(err).To(MatchError(ContainSubstring(`argument "a,b" contains a comma`)))
	})

	Describe("file inputs", func() {
		var dir, plan, config string

		BeforeEach(func() {
			dir = GinkgoT().TempDir()
			plan, config = filepath.Join(dir, "plan, one.yaml"), filepath.Join(dir, "config.json")
			Expect(os.WriteFile(plan, []byte("kind: TestPlan\n"), 0o600)).To(Succeed())
			Expect(os.WriteFile(config, []byte(`{"env":"uat"}`), 0o600)).To(Succeed())
		})

		decode := func(exec *CommandExecutor, argv ...string) (*ExecutionRequest, error) {
			encoded, _, _, err := encode(argv...)
			Expect(err).NotTo(HaveOccurred())
			req, err := encoded.HTTPRequest(context.Background(), "http://server.example")
			Expect(err).NotTo(HaveOccurred())
			op := exec.FindOperation(req.Method, req.URL.EscapedPath())
			Expect(op).NotTo(BeNil())
			decoded, err := exec.ExtractRequestFromHTTP(req, op)
			DeferCleanup(decoded.Cleanup)
			return decoded, err
		}

		readAll := func(paths ...string) []string {
			var contents []string
			for _, path := range paths {
				data, err := os.ReadFile(path)
				Expect(err).NotTo(HaveOccurred())
				contents = append(contents, filepath.Base(path)+"="+string(data))
			}
			return contents
		}

		It("publishes file flags and file positionals as x-clicky-file in the schema", func() {
			cmd, _, err := root.Find([]string{"policy", "upload"})
			Expect(err).NotTo(HaveOccurred())
			op, err := NewConverter(DefaultConfig()).ConvertCommand(cmd)
			Expect(err).NotTo(HaveOccurred())
			Expect(op.Schema.Properties["config"].Extensions).To(HaveKeyWithValue("x-clicky-file", true))
			Expect(op.Schema.Properties["args"].Extensions).To(HaveKeyWithValue("x-clicky-file", true))
			Expect(op.Schema.Properties["note"].Extensions).NotTo(HaveKey("x-clicky-file"))
		})

		It("uploads the files as multipart and decodes them to server-side copies, other flags unchanged", func() {
			decoded, err := decode(executor, "policy", "upload", plan, "--config", config, "--note", "x, y")
			Expect(err).NotTo(HaveOccurred())
			Expect(decoded.Flags).To(HaveKeyWithValue("note", "x, y"))
			Expect(decoded.Flags).To(HaveLen(2))
			Expect(decoded.Flags["config"]).NotTo(Equal(config))
			Expect(readAll(decoded.Args...)).To(Equal([]string{"plan, one.yaml=kind: TestPlan\n"}))
			Expect(readAll(decoded.Flags["config"])).To(Equal([]string{`config.json={"env":"uat"}`}))

			Expect(decoded.Cleanup()).To(Succeed())
			_, err = os.Stat(decoded.Args[0])
			Expect(os.IsNotExist(err)).To(BeTrue(), "upload removed after cleanup, got %v", err)
		})

		It("refuses a directory with a clear error before sending anything", func() {
			_, _, _, err := encode("policy", "upload", dir)
			Expect(err).To(MatchError(ContainSubstring(dir + " is a directory")))
		})

		It("refuses an upload larger than the executor's cap", func() {
			service, err := NewConverter(DefaultConfig()).ConvertCommandTree(root)
			Expect(err).NotTo(HaveOccurred())
			capped := NewCommandExecutor(service, &ExecutorConfig{Enabled: true, PathPrefix: "/api/v1", MaxUploadBytes: 4})
			_, err = decode(capped, "policy", "upload", plan)
			var status *entity.StatusError
			Expect(errors.As(err, &status)).To(BeTrue(), "got %v", err)
			Expect(status.StatusCode()).To(Equal(http.StatusRequestEntityTooLarge))
		})
	})
})
