//go:build linux

package process

import (
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Table on linux", func() {
	const stat = "42 (tmux: (server) x) S 7 41 41 0 -1 4194560 1 2 3 4 5 6 7 8 20 0 1 0 250 1000 200 18446744073709551615"
	boot := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)

	It("reads a name that holds spaces and parentheses, and a start in ticks since boot", func() {
		dir := GinkgoT().TempDir()
		Expect(os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0o600)).To(Succeed())
		started := boot.Add(2500 * time.Millisecond)
		Expect(readEntry(dir, 42, boot)).To(Equal(Process{
			PID: 42, PPID: 7, PGID: 41, UID: os.Getuid(), Name: "tmux: (server) x", Status: "sleeping", Active: true, StartedAt: &started,
		}))
	})

	It("keeps a process whose stat is denied, rather than failing the table", func() {
		if os.Getuid() == 0 {
			Skip("root is denied nothing")
		}
		dir := GinkgoT().TempDir()
		Expect(os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0o000)).To(Succeed())
		Expect(readEntry(dir, 42, boot)).To(Equal(Process{PID: 42, UID: os.Getuid(), Status: "hidden"}))
	})
})
