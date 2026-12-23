//go:build darwin

package process

import (
	"context"
	"os"
	"unsafe"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("ReadUsage on darwin", func() {
	It("lays struct proc_taskinfo out as the SDK does", func() {
		var info taskInfo
		Expect([]uintptr{unsafe.Sizeof(info), unsafe.Offsetof(info.TotalUser), unsafe.Offsetof(info.Policy), unsafe.Offsetof(info.Running)}).
			To(Equal([]uintptr{96, 16, 48, 88}))
	})

	It("reports a permission error for another user's process", func() {
		if os.Getuid() == 0 {
			Skip("root may read every process")
		}
		_, err := ReadUsage(context.Background(), 1)
		Expect(err).To(MatchError(os.ErrPermission))
	})
})
