package entity

import (
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("ContextWithWorkingDir", func() {
	var workspace, nested string

	BeforeEach(func() {
		workspace = GinkgoT().TempDir()
		nested = filepath.Join(workspace, "nested")
		Expect(os.Mkdir(nested, 0o700)).To(Succeed())
	})

	It("accepts the root and stores a normalized path for a descendant", func(ctx SpecContext) {
		rootCtx, err := ContextWithWorkingDir(ctx, workspace, workspace)
		Expect(err).NotTo(HaveOccurred())
		childCtx, err := ContextWithWorkingDir(ctx, nested+string(filepath.Separator)+".", workspace)
		Expect(err).NotTo(HaveOccurred())
		Expect([]string{WorkingDirFromContext(rootCtx), WorkingDirFromContext(childCtx)}).To(Equal([]string{workspace, nested}))
	})

	It("requires an absolute trusted root", func(ctx SpecContext) {
		for _, root := range []string{"", "relative"} {
			_, err := ContextWithWorkingDir(ctx, nested, root)
			Expect(err).To(MatchError(ContainSubstring("working directory root must be an absolute path")))
		}
	})

	It("refuses a missing directory or a regular file", func(ctx SpecContext) {
		file := filepath.Join(workspace, "file")
		Expect(os.WriteFile(file, nil, 0o600)).To(Succeed())
		_, err := ContextWithWorkingDir(ctx, file, workspace)
		Expect(err).To(MatchError(ContainSubstring("is not a directory")))
		_, err = ContextWithWorkingDir(ctx, filepath.Join(workspace, "missing"), workspace)
		Expect(err).To(MatchError(os.ErrNotExist))
	})

	It("refuses parent components before normalizing a path", func(ctx SpecContext) {
		dir := strings.Join([]string{nested, "..", "nested"}, string(filepath.Separator))
		_, err := ContextWithWorkingDir(ctx, dir, workspace)
		Expect(err).To(MatchError(ContainSubstring("parent components")))
	})

	It("refuses symlinks that leave the root and accepts relative symlinks within it", func(ctx SpecContext) {
		inside := filepath.Join(workspace, "inside")
		Expect(os.Symlink("nested", inside)).To(Succeed())
		outside := filepath.Join(workspace, "outside")
		Expect(os.Symlink("..", outside)).To(Succeed())

		bound, err := ContextWithWorkingDir(ctx, inside, workspace)
		Expect(err).NotTo(HaveOccurred())
		Expect(WorkingDirFromContext(bound)).To(Equal(inside))
		_, err = ContextWithWorkingDir(ctx, outside, workspace)
		Expect(err).To(HaveOccurred())
	})
})
