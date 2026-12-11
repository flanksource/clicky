package rpc

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"

	"github.com/flanksource/clicky"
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
