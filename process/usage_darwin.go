package process

import (
	"context"
	"fmt"
	"math/bits"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	gops "github.com/shirou/gopsutil/v4/process"
)

const pidTaskInfo = 4 // PROC_PIDTASKINFO

// taskInfo is struct proc_taskinfo of sys/proc_info.h, whose times are in
// mach ticks.
type taskInfo struct {
	VirtualSize, ResidentSize  uint64
	TotalUser, TotalSystem     uint64
	ThreadsUser, ThreadsSystem uint64
	Policy                     int32
	Faults, Pageins, CowFaults int32
	MessagesSent               int32
	MessagesReceived           int32
	SyscallsMach, SyscallsUnix int32
	ContextSwitches            int32
	Threads, Running           int32
	Priority                   int32
}

type libprocFuncs struct {
	pidInfo, pidFDInfo uintptr
	numer, denom       uint32
}

// libproc is what libSystem, which every darwin process has loaded, reads
// other processes with.
var libproc = sync.OnceValues(func() (libprocFuncs, error) {
	var funcs libprocFuncs
	var err error
	if funcs.pidInfo, err = purego.Dlsym(purego.RTLD_DEFAULT, "proc_pidinfo"); err != nil {
		return funcs, fmt.Errorf("find proc_pidinfo: %w", err)
	}
	if funcs.pidFDInfo, err = purego.Dlsym(purego.RTLD_DEFAULT, "proc_pidfdinfo"); err != nil {
		return funcs, fmt.Errorf("find proc_pidfdinfo: %w", err)
	}
	timebase, err := purego.Dlsym(purego.RTLD_DEFAULT, "mach_timebase_info")
	if err != nil {
		return funcs, fmt.Errorf("find mach_timebase_info: %w", err)
	}
	var ratio struct{ numer, denom uint32 }
	if status, _, _ := purego.SyscallN(timebase, uintptr(unsafe.Pointer(&ratio))); int32(status) != 0 || ratio.denom == 0 {
		return funcs, fmt.Errorf("mach_timebase_info returned %d with ratio %d/%d", int32(status), ratio.numer, ratio.denom)
	}
	funcs.numer, funcs.denom = ratio.numer, ratio.denom
	return funcs, nil
})

// read calls one of the proc_pid* functions, which all take three values and
// then a buffer, and is how many bytes it wrote; with no buffer, how many it
// would. They answer 0 both for nothing to write and for a failure, and leave
// errno alone in the first case, so an error comes with 0 bytes only.
func (f libprocFuncs) read(function uintptr, buffer []byte, pid, second, third uintptr) (int, error) {
	var written, errno uintptr
	if len(buffer) == 0 {
		written, _, errno = purego.SyscallN(function, pid, second, third, 0, 0)
	} else {
		written, _, errno = purego.SyscallN(function, pid, second, third, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
	}
	if int32(written) > 0 {
		return int(int32(written)), nil
	}
	// errno is an int: the rest of the word is not it.
	if number := syscall.Errno(uint32(errno)); number != 0 {
		return 0, number
	}
	return 0, nil
}

// ReadUsage is what pid uses now. Another user's process is an
// os.ErrPermission, and one that exited or is a zombie a syscall.ESRCH: never
// a usage of zero.
func ReadUsage(ctx context.Context, pid int) (Usage, error) {
	if err := ctx.Err(); err != nil {
		return Usage{}, err
	}
	funcs, err := libproc()
	if err != nil {
		return Usage{}, err
	}
	var info taskInfo
	buffer := unsafe.Slice((*byte)(unsafe.Pointer(&info)), unsafe.Sizeof(info))
	read, err := funcs.read(funcs.pidInfo, buffer, uintptr(pid), pidTaskInfo, 0)
	if err != nil {
		return Usage{}, fmt.Errorf("read usage of process %d: %w", pid, err)
	}
	if read != len(buffer) {
		return Usage{}, fmt.Errorf("read usage of process %d: got %d bytes, want %d", pid, read, len(buffer))
	}
	usage := Usage{
		CPUTime:  funcs.duration(info.TotalUser + info.TotalSystem),
		RSSBytes: info.ResidentSize, VMSBytes: info.VirtualSize, State: gops.Sleep,
	}
	if info.Running > 0 {
		usage.State = gops.Running
	}
	return usage, nil
}

func (f libprocFuncs) duration(ticks uint64) time.Duration {
	high, low := bits.Mul64(ticks, uint64(f.numer))
	nanoseconds, _ := bits.Div64(high, low, uint64(f.denom))
	return time.Duration(nanoseconds)
}
