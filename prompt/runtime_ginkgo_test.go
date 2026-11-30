package prompt

import (
	"context"
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("runtime page prompts", func() {
	It("carries runtime, page and files on the pending snapshot wire shape", func() {
		manager := NewManager(nil)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		files := map[string]string{"pages/approve.tsx": "export default () => null"}
		go func() {
			_, _ = manager.Ask(ctx, Prompt{ID: "page", Schema: TextSchema("Name", false), Runtime: "clicky-ui", Page: "pages/approve.tsx", Files: files})
		}()
		Eventually(func() bool { _, ok := manager.Pending("page"); return ok }).Should(BeTrue())
		snapshot, ok := manager.Snapshot("page")
		Expect(ok).To(BeTrue())
		wire, err := json.Marshal(snapshot)
		Expect(err).NotTo(HaveOccurred())
		var decoded map[string]any
		Expect(json.Unmarshal(wire, &decoded)).To(Succeed())
		Expect(decoded).To(HaveKeyWithValue("runtime", "clicky-ui"))
		Expect(decoded).To(HaveKeyWithValue("page", "pages/approve.tsx"))
		Expect(decoded).To(HaveKeyWithValue("files", map[string]any{"pages/approve.tsx": "export default () => null"}))
	})
})
