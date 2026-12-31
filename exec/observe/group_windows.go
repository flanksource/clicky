package observe

import "syscall"

func createsProcessGroup(attr *syscall.SysProcAttr) bool {
	return attr != nil && attr.CreationFlags&syscall.CREATE_NEW_PROCESS_GROUP != 0
}
