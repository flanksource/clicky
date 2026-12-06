package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"

	"github.com/flanksource/clicky/api"
	"github.com/flanksource/clicky/entity"
	"github.com/flanksource/clicky/route"
	"github.com/flanksource/clicky/rpc"
)

type widget struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Tags   []string          `json:"tags,omitempty"`
	Labels map[string]string `json:"labels,omitempty"`
	Count  int               `json:"count"`
}

type widgetGetOpts struct {
	ID      string `args:"true" required:"true" help:"Widget id"`
	Verbose bool   `flag:"verbose" help:"Include tags"`
}

func (widgetGetOpts) GetName() string { return "get <id>" }

type widgetListOpts struct {
	Tags  []string `flag:"tags" help:"Tags"`
	Count int      `flag:"count" default:"2" help:"How many"`
}

func (widgetListOpts) GetName() string { return "list" }

type widgetFailOpts struct {
	Reason string `flag:"reason" help:"Why"`
}

func (widgetFailOpts) GetName() string { return "fail" }

type gadget struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

func (g gadget) GetID() string   { return g.Key }
func (g gadget) GetName() string { return g.Name }

type gadgetListOpts struct{}

func init() {
	entity.RegisterEntity(entity.Entity[gadget, gadgetListOpts, gadget]{
		Name: "gadget",
		List: func(gadgetListOpts) ([]gadget, error) {
			return []gadget{{Key: "g1", Name: "one"}, {Key: "g2", Name: "two"}}, nil
		},
	})
}

// widgetTree builds the same command tree the server and the client each run,
// as one binary does in both roles. calls records where each command body ran.
func widgetTree(where string, calls *[]string) *cobra.Command {
	root := &cobra.Command{Use: "app", SilenceUsage: true, SilenceErrors: true}
	root.PersistentFlags().String("context", "", "Context")
	group := &cobra.Command{Use: "widget"}
	root.AddCommand(group)
	entity.AddNamedCommandWithContext("get", group, widgetGetOpts{}, func(_ context.Context, opts widgetGetOpts) (*widget, error) {
		*calls = append(*calls, where+":get")
		w := &widget{ID: opts.ID, Name: "widget " + opts.ID, Count: 1}
		if opts.Verbose {
			w.Tags, w.Labels = []string{"a", "b"}, map[string]string{"env": "dev"}
		}
		return w, nil
	})
	entity.AddNamedCommand("list", group, widgetListOpts{}, func(opts widgetListOpts) ([]widget, error) {
		*calls = append(*calls, where+":list")
		var out []widget
		for i := range opts.Count {
			out = append(out, widget{ID: fmt.Sprint(i), Name: "w", Tags: opts.Tags, Count: i})
		}
		return out, nil
	})
	entity.AddNamedCommand("fail", group, widgetFailOpts{}, func(opts widgetFailOpts) (*widget, error) {
		*calls = append(*calls, where+":fail")
		return nil, errors.New("refused: " + opts.Reason)
	})
	echo := &cobra.Command{Use: "echo", Args: cobra.ArbitraryArgs, RunE: func(cmd *cobra.Command, args []string) error {
		*calls = append(*calls, where+":echo")
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "said "+strings.Join(args, " "))
		return err
	}}
	root.AddCommand(echo)
	migrate := &cobra.Command{Use: "migrate", RunE: func(*cobra.Command, []string) error {
		*calls = append(*calls, where+":migrate")
		return nil
	}}
	entity.MarkLocalOnly(migrate)
	root.AddCommand(migrate)
	login := &cobra.Command{Use: "login", RunE: func(*cobra.Command, []string) error {
		*calls = append(*calls, where+":login")
		return nil
	}}
	MarkClientCommand(login)
	root.AddCommand(login)
	entity.GenerateCLI(root)
	return root
}

var _ = Describe("remote execution", func() {
	var (
		calls     []string
		server    *httptest.Server
		client    *cobra.Command
		target    *Target
		gotAuth   string
		gotHeader string
		rejectAll bool
	)

	BeforeEach(func() {
		calls, gotAuth, gotHeader, rejectAll = nil, "", "", false
		swagger := rpc.NewSwaggerServer(&rpc.ServeConfig{
			Executor: &rpc.ExecutorConfig{Enabled: true, SkipPreRun: true, PathPrefix: "/api/v1"},
		}, widgetTree("server", &calls), &rpc.OpenAPIConfig{})
		mux := http.NewServeMux()
		swagger.RegisterRoutes(route.NewRouter(mux))
		server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotAuth, gotHeader = r.Header.Get("Authorization"), r.Header.Get("X-Context")
			if rejectAll {
				http.Error(w, `{"error":"session expired"}`, http.StatusUnauthorized)
				return
			}
			mux.ServeHTTP(w, r)
		}))
		DeferCleanup(server.Close)

		target = &Target{
			Name:      "uat",
			BaseURL:   server.URL,
			Headers:   map[string]string{"X-Context": "uat-env"},
			Token:     func(context.Context) (string, error) { return "tok-1", nil },
			LoginHint: "app login " + server.URL,
		}
		client = widgetTree("client", &calls)
		Install(client, Options{Resolve: func(cmd *cobra.Command) (*Target, error) {
			if ctx, _ := cmd.Flags().GetString("context"); ctx == "local" {
				return nil, nil
			}
			return target, nil
		}})
	})

	call := func(argv ...string) (any, error) {
		cmd, rest, err := client.Find(argv)
		Expect(err).NotTo(HaveOccurred())
		Expect(cmd.ParseFlags(rest)).To(Succeed())
		return Call(context.Background(), target, cmd, cmd.Flags().Args(), CallOptions{})
	}

	execute := func(argv ...string) (string, error) {
		var out bytes.Buffer
		client.SetOut(&out)
		client.SetArgs(argv)
		err := client.Execute()
		return out.String(), err
	}

	It("decodes a typed pointer result identical to the local one", func() {
		result, err := call("widget", "get", "W 1", "--verbose")
		Expect(err).NotTo(HaveOccurred())
		Expect(result).To(Equal(&widget{ID: "W 1", Name: "widget W 1", Tags: []string{"a", "b"}, Labels: map[string]string{"env": "dev"}, Count: 1}))
		Expect(calls).To(Equal([]string{"server:get"}))
		Expect(gotAuth).To(Equal("Bearer tok-1"))
		Expect(gotHeader).To(Equal("uat-env"))
	})

	It("decodes a slice result and leaves unchanged flags to the server's defaults", func() {
		result, err := call("widget", "list", "--tags", "x,y")
		Expect(err).NotTo(HaveOccurred())
		Expect(result).To(Equal([]widget{{ID: "0", Name: "w", Tags: []string{"x", "y"}, Count: 0}, {ID: "1", Name: "w", Tags: []string{"x", "y"}, Count: 1}}))
	})

	It("returns the server's error with its exit code", func() {
		_, err := call("widget", "fail", "--reason", "nope")
		var remoteErr *Error
		Expect(errors.As(err, &remoteErr)).To(BeTrue(), "got %v", err)
		Expect(remoteErr.StatusCode).To(Equal(http.StatusInternalServerError))
		Expect(remoteErr.Message).To(ContainSubstring("refused: nope"))
	})

	It("names the login command when the server rejects the credentials", func() {
		rejectAll = true
		_, err := call("widget", "get", "W1")
		Expect(errors.Is(err, ErrUnauthorized)).To(BeTrue(), "got %v", err)
		Expect(err.Error()).To(ContainSubstring("run: app login " + server.URL))
	})

	It("prints a raw cobra command's captured stdout", func() {
		out, err := execute("echo", "hello", "world")
		Expect(err).NotTo(HaveOccurred())
		Expect(out).To(Equal("said hello world\n"))
		Expect(calls).To(Equal([]string{"server:echo"}))
	})

	It("refuses a local-only command against a remote target", func() {
		_, err := execute("migrate")
		Expect(err).To(MatchError(ContainSubstring(`app migrate runs only in this process and cannot run against the remote context "uat"`)))
		Expect(calls).To(BeEmpty())
	})

	It("runs a client command in this process", func() {
		_, err := execute("login")
		Expect(err).NotTo(HaveOccurred())
		Expect(calls).To(Equal([]string{"client:login"}))
	})

	It("decodes the paged envelope a plain-array list answers with into typed rows and page facts", func() {
		op := &rpc.RPCOperation{Name: "widget list", ResponseType: reflect.TypeOf(widget{}), ResponseArray: true}
		result, err := decodeResult(op, []byte(`{"data":[{"id":"1","name":"w","count":3}],"page":{"limit":50,"offset":0,"total":7}}`))
		Expect(err).NotTo(HaveOccurred())
		paged, ok := result.(api.Paged)
		Expect(ok).To(BeTrue(), "got %T", result)
		Expect(paged.PageRows()).To(Equal([]widget{{ID: "1", Name: "w", Count: 3}}))
		Expect(paged.PageMetadata()).To(Equal(api.PageInfo{Limit: 50, Total: 7}))
	})

	It("decodes the paged envelope a command declaring a slice result answers with", func() {
		op := &rpc.RPCOperation{Name: "widget list", ResponseType: reflect.TypeOf([]widget{})}
		result, err := decodeResult(op, []byte(`{"data":[{"id":"2","name":"v","count":1}],"page":{"limit":10,"offset":10,"total":11}}`))
		Expect(err).NotTo(HaveOccurred())
		Expect(result.(api.Paged).PageRows()).To(Equal([]widget{{ID: "2", Name: "v", Count: 1}}))
	})

	It("decodes an entity list so it marshals exactly as the server sent it, _id included", func() {
		result, err := call("gadget")
		Expect(err).NotTo(HaveOccurred())
		local, err := json.Marshal(result)
		Expect(err).NotTo(HaveOccurred())

		resp, err := http.Get(server.URL + "/api/v1/gadget") //nolint:noctx
		Expect(err).NotTo(HaveOccurred())
		defer resp.Body.Close() //nolint:errcheck
		wire, err := io.ReadAll(resp.Body)
		Expect(err).NotTo(HaveOccurred())
		Expect(local).To(MatchJSON(wire))
		Expect(string(local)).To(ContainSubstring(`"_id":"g1"`))
	})

	It("runs locally when Resolve returns no target", func() {
		out, err := execute("echo", "hi", "--context", "local")
		Expect(err).NotTo(HaveOccurred())
		Expect(out).To(Equal("said hi\n"))
		Expect(calls).To(Equal([]string{"client:echo"}))
	})
})
