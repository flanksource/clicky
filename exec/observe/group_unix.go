//go:build unix

package observe

import "syscall"

func createsProcessGroup(attr *syscall.SysProcAttr) bool {
	return attr != nil && (attr.Setsid || (attr.Setpgid || attr.Foreground) && attr.Pgid == 0)
}
