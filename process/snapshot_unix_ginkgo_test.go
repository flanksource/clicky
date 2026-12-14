//go:build !windows

package process

import (
	"context"
	"os"
	"os/user"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("process snapshots from ps", func() {
	It("leaves the ps it runs out of the caller's own subtree", func() {
		snapshot, err := Discover(context.Background(), SnapshotOptions{})
		Expect(err).NotTo(HaveOccurred())
		Expect(snapshot.Subtree(os.Getpid())).NotTo(ContainElement(HaveField("Command", HavePrefix("ps -eo "+psFormat))))
		self, found := snapshot.Get(os.Getpid())
		Expect(found).To(BeTrue(), "the caller itself is still listed")
		Expect(self.PID).To(Equal(os.Getpid()))
		owner, err := user.Current()
		Expect(err).NotTo(HaveOccurred())
		Expect([]any{self.UID, self.User}).To(Equal([]any{os.Getuid(), owner.Username}), "the caller is listed with its owner")
	})
})
