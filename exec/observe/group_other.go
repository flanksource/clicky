//go:build !unix && !windows

package observe

import "syscall"

func createsProcessGroup(*syscall.SysProcAttr) bool { return false }
