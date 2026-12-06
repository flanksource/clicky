package remote

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"

	"github.com/flanksource/clicky/entity"
	"github.com/flanksource/clicky/route"
	"github.com/flanksource/clicky/rpc"
	"github.com/flanksource/clicky/task"
)

type buildOpts struct {
	Name   string `args:"true" required:"true" help:"What to build"`
	Fail   bool   `flag:"fail" help:"Fail the build"`
	NoWait bool   `flag:"no-wait" help:"Return the task id at once"`
}

func (buildOpts) GetName() string { return "build <name>" }

// buildStep is how long each of the background build's two steps takes, long
// enough that a client returning at once provably did not wait for it.
const buildStep = 300 * time.Millisecond

// buildTree serves `build <name>`, which starts a background task run and
// returns its handle, the way a served command hands long work to the task API.
func buildTree() *cobra.Command {
	root := &cobra.Command{Use: "app", SilenceUsage: true, SilenceErrors: true}
	entity.AddNamedCommand("build", root, buildOpts{}, func(opts buildOpts) (entity.TaskHandle, error) {
		run := task.StartManagedRun("build " + opts.Name)
		run.SetDetailsProvider(func() any { return map[string]any{"built": opts.Name} })
		go func() {
			time.Sleep(buildStep)
			run.Task().Infof("compiling %s", opts.Name)
			time.Sleep(buildStep)
			if opts.Fail {
				run.Finish(task.StatusFailed, errors.New("compile failed"))
				return
			}
			run.Finish(task.StatusSuccess, nil)
		}()
		return entity.TaskHandle{TaskID: run.ID()}, nil
	})
	entity.GenerateCLI(root)
	return root
}

var _ = Describe("remote task follow", func() {
	var (
		client  *cobra.Command
		target  *Target
		gotAuth []string
		authMu  sync.Mutex
	)

	BeforeEach(func() {
		gotAuth = nil
		mux := http.NewServeMux()
		router := route.NewRouter(mux)
		rpc.NewSwaggerServer(&rpc.ServeConfig{
			Executor: &rpc.ExecutorConfig{Enabled: true, SkipPreRun: true, PathPrefix: "/api/v1"},
		}, buildTree(), &rpc.OpenAPIConfig{}).RegisterRoutes(router)
		task.RegisterHandlers(router, "/api/v1")
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authMu.Lock()
			gotAuth = append(gotAuth, r.URL.Path+" "+r.Header.Get("Authorization"))
			authMu.Unlock()
			mux.ServeHTTP(w, r)
		}))
		DeferCleanup(server.Close)
		target = &Target{
			Name:    "uat",
			BaseURL: server.URL,
			Token:   func(context.Context) (string, error) { return "tok-1", nil },
		}
		client = buildTree()
	})

	call := func(opts CallOptions, argv ...string) (any, error) {
		cmd, rest, err := client.Find(argv)
		Expect(err).NotTo(HaveOccurred())
		Expect(cmd.ParseFlags(rest)).To(Succeed())
		return Call(context.Background(), target, cmd, cmd.Flags().Args(), opts)
	}

	It("follows the started run to completion and returns its result, sending the token on every request", func() {
		result, err := call(CallOptions{}, "build", "alpha")
		Expect(err).NotTo(HaveOccurred())
		Expect(result).To(Equal(map[string]any{"built": "alpha"}))
		authMu.Lock()
		defer authMu.Unlock()
		Expect(gotAuth).To(ContainElement("/api/v1/tasks/stream Bearer tok-1"))
	})

	It("returns the run's error when the run fails", func() {
		_, err := call(CallOptions{}, "build", "beta", "--fail")
		Expect(err).To(MatchError(ContainSubstring("compile failed")))
	})

	It("returns the handle at once without following when NoWait is set", func() {
		started := time.Now()
		result, err := call(CallOptions{NoWait: true}, "build", "gamma")
		Expect(err).NotTo(HaveOccurred())
		Expect(time.Since(started)).To(BeNumerically("<", buildStep))
		handle, ok := result.(entity.TaskHandle)
		Expect(ok).To(BeTrue(), "got %T", result)
		Expect(handle.TaskID).NotTo(BeEmpty())
	})

	It("asks the host's NoWait for each command run through Install", func() {
		Install(client, Options{
			Resolve: func(*cobra.Command) (*Target, error) { return target, nil },
			NoWait: func(cmd *cobra.Command) bool {
				noWait, err := cmd.Flags().GetBool("no-wait")
				Expect(err).NotTo(HaveOccurred())
				return noWait
			},
		})
		var rendered []any
		original := entity.RenderResult
		entity.RenderResult = func(_ context.Context, value any) error {
			rendered = append(rendered, value)
			return nil
		}
		DeferCleanup(func() { entity.RenderResult = original })
		client.SetArgs([]string{"build", "delta", "--no-wait"})
		Expect(client.Execute()).To(Succeed())
		Expect(rendered).To(HaveLen(1))
		Expect(rendered[0]).To(BeAssignableToTypeOf(entity.TaskHandle{}))
	})
})
