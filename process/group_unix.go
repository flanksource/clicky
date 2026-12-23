//go:build !darwin && !linux && !windows

package process

import "syscall"

// processGroup is pid's process group, 0 when it cannot be read.
func processGroup(pid int) int {
	group, err := syscall.Getpgid(pid)
	if err != nil {
		return 0
	}
	return group
}
