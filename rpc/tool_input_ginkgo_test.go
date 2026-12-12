package rpc

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// A tool call (MCP, chat) is one flat argument object. ToolExecutionRequest is
// the one place that decides which inputs are CLI positionals and which flags.
var _ = Describe("ToolExecutionRequest", func() {
	const dataFile = "orders.json"

	pretty := &RPCOperation{Parameters: []RPCParameter{
		{Name: "file", Type: "string", In: "query", Positional: true},
		{Name: "schema", Type: "string", In: "query"},
	}}

	DescribeTable("delivers the positional as args and the rest as flags",
		func(input map[string]any) {
			request, err := ToolExecutionRequest(pretty, input)
			Expect(err).NotTo(HaveOccurred())
			Expect(request.Args).To(Equal([]string{dataFile}))
			Expect(request.Flags).To(Equal(map[string]string{"schema": "s.yaml"}))
		},
		Entry("named positional", map[string]any{"file": dataFile, "schema": "s.yaml"}),
		Entry("generic args array", map[string]any{"args": []any{dataFile}, "schema": "s.yaml"}),
		Entry("generic args as a bare string", map[string]any{"args": dataFile, "schema": "s.yaml"}),
	)

	It("puts positional path ids first, in operation order, then the generic args", func() {
		op := &RPCOperation{Parameters: []RPCParameter{
			{Name: "id", In: "path", Positional: true},
			{Name: "child", In: "path", Positional: true},
			{Name: "format", In: "query"},
		}}
		request, err := ToolExecutionRequest(op, map[string]any{"child": "c-2", "id": "abc-123", "args": []any{"extra"}, "format": "json"})
		Expect(err).NotTo(HaveOccurred())
		Expect(request.Args).To(Equal([]string{"abc-123", "c-2", "extra"}))
		Expect(request.Flags).To(Equal(map[string]string{"format": "json"}))
	})

	It("delivers a flag-backed path id as its flag", func() {
		op := &RPCOperation{Parameters: []RPCParameter{{Name: "id", Type: "string", In: "path"}}}
		request, err := ToolExecutionRequest(op, map[string]any{"id": "resource-123"})
		Expect(err).NotTo(HaveOccurred())
		Expect(request.Args).To(BeEmpty())
		Expect(request.Flags).To(Equal(map[string]string{"id": "resource-123"}))
	})

	It("keeps every key but args a flag when there is no operation", func() {
		request, err := ToolExecutionRequest(nil, map[string]any{"file": dataFile, "args": []any{"x"}})
		Expect(err).NotTo(HaveOccurred())
		Expect(request.Args).To(Equal([]string{"x"}))
		Expect(request.Flags).To(Equal(map[string]string{"file": dataFile}))
	})

	It("encodes JSON-backed flags as JSON and native slices as CSV", func() {
		op := &RPCOperation{Schema: Schema{Properties: map[string]Property{
			"source": {Type: "object"},
			"links":  {Type: "array", Items: &Property{}},
			"tags":   {Type: "array", Items: &Property{Type: "string"}},
			"raw":    {},
		}}}
		request, err := ToolExecutionRequest(op, map[string]any{
			"source": map[string]any{"uri": "s3://bucket"},
			"links":  []any{map[string]any{"uri": "a"}},
			"tags":   []any{"x", "y"},
			"raw":    true,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(request.Flags).To(Equal(map[string]string{
			"source": `{"uri":"s3://bucket"}`,
			"links":  `[{"uri":"a"}]`,
			"tags":   "x,y",
			"raw":    "true",
		}))
	})
})
