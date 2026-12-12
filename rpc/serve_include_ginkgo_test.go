package rpc

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"

	"github.com/flanksource/clicky"
	"github.com/flanksource/clicky/entity"
	"github.com/flanksource/clicky/route"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/cobra"
)

var _ = Describe("serving a mixed command tree through an operation filter", func() {
	const entityName, plainName = "rpc-include-spec", "plain-include-spec"
	var mux *http.ServeMux

	BeforeEach(func() {
		if _, registered := clicky.GetEntity(entityName); !registered {
			clicky.NewEntity[rpcFilterEntity, struct{}, rpcFilterEntity](entityName).
				List(func(struct{}) ([]rpcFilterEntity, error) { return []rpcFilterEntity{{ID: "1"}}, nil }).
				Register()
		}
		root := &cobra.Command{Use: "mixed"}
		root.AddCommand(&cobra.Command{Use: plainName, Run: func(*cobra.Command, []string) {}})
		clicky.GenerateCLI(root)
		server := NewSwaggerServer(&ServeConfig{
			Host: "localhost", Port: 8080,
			Executor: &ExecutorConfig{Enabled: true, SkipPreRun: true, PathPrefix: "/api/v1"},
			Include:  func(op *RPCOperation) bool { return op.Clicky != nil && op.Clicky.Entity != "" },
		}, root, &OpenAPIConfig{})
		mux = http.NewServeMux()
		server.RegisterRoutes(route.NewRouter(mux))
	})

	serve := func(method, path string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(method, path, nil))
		return recorder
	}

	It("routes and documents the entity operations but not the plain command", func() {
		var spec struct {
			Paths map[string]any `json:"paths"`
		}
		Expect(json.Unmarshal(serve(http.MethodGet, "/api/openapi.json").Body.Bytes(), &spec)).To(Succeed())
		Expect(spec.Paths).To(HaveKey("/api/v1/" + entityName))
		Expect(spec.Paths).NotTo(HaveKey("/api/v1/" + plainName))

		Expect(serve(http.MethodGet, "/api/v1/"+entityName).Code).To(Equal(http.StatusOK))
		Expect(serve(http.MethodPost, "/api/v1/"+plainName).Code).To(Equal(http.StatusNotFound))
	})
})

type plainSubCommandOptions struct {
	Note string `flag:"note"`
}

var _ = Describe("a plain sub command mounted under an entity", func() {
	const entityName, plainAction, entityAction = "rpc-plain-sub-spec", "plain-probe", "action-probe"
	var root *cobra.Command
	var mux *http.ServeMux
	run := func(plainSubCommandOptions) (any, error) { return nil, nil }

	BeforeEach(func() {
		if _, registered := clicky.GetEntity(entityName); !registered {
			clicky.NewEntity[rpcFilterEntity, struct{}, rpcFilterEntity](entityName).
				List(func(struct{}) ([]rpcFilterEntity, error) { return []rpcFilterEntity{{ID: "1"}}, nil }).
				Register()
			clicky.RegisterSubCommandFn(entityName, func(parent *cobra.Command) {
				clicky.AddNamedCommand(plainAction, parent, plainSubCommandOptions{}, run)
			}, clicky.SubCommandOptions{Plain: true})
			clicky.RegisterSubCommandFn(entityName, func(parent *cobra.Command) {
				clicky.AddNamedCommand(entityAction, parent, plainSubCommandOptions{}, run)
			})
		}
		root = &cobra.Command{Use: "plain-sub"}
		clicky.GenerateCLI(root)
		server := NewSwaggerServer(&ServeConfig{
			Host: "localhost", Port: 8080,
			Executor: &ExecutorConfig{Enabled: true, SkipPreRun: true, PathPrefix: "/api/v1"},
		}, root, &OpenAPIConfig{})
		mux = http.NewServeMux()
		server.RegisterRoutes(route.NewRouter(mux))
	})

	serve := func(method, path string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(method, path, nil))
		return recorder
	}

	It("stays CLI-only even when the server has no operation filter", func() {
		plain, _, err := root.Find([]string{entityName, plainAction})
		Expect(err).NotTo(HaveOccurred())
		Expect(plain.Name()).To(Equal(plainAction))
		Expect(entity.GetCommandOpenAPIMeta(plain)).To(Or(BeNil(), HaveField("Entity", BeEmpty())))

		var spec struct {
			Paths map[string]any `json:"paths"`
		}
		Expect(json.Unmarshal(serve(http.MethodGet, "/api/openapi.json").Body.Bytes(), &spec)).To(Succeed())
		Expect(spec.Paths).To(HaveKey("/api/v1/" + entityName))
		Expect(spec.Paths).To(HaveKey("/api/v1/" + entityName + "/" + entityAction))
		Expect(spec.Paths).NotTo(HaveKey("/api/v1/" + entityName + "/" + plainAction))
		Expect(serve(http.MethodGet, "/api/v1/"+entityName).Code).To(Equal(http.StatusOK))
		Expect(serve(http.MethodPost, "/api/v1/"+entityName+"/"+plainAction).Code).To(Equal(http.StatusNotFound))

		var entities []EntityDTO
		Expect(json.Unmarshal(serve(http.MethodGet, "/api/entities").Body.Bytes(), &entities)).To(Succeed())
		for _, e := range entities {
			for _, action := range e.Actions {
				Expect(action.Name).NotTo(Equal(plainAction), "entity %q", e.Name)
			}
		}
	})
})
