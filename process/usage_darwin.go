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
	pidInfo      uintptr
	numer, denom uint32
}

// libproc is what libSystem, which every darwin process has loaded, reads
// other processes with.
var libproc = sync.OnceValues(func() (libprocFuncs, error) {
	var funcs libprocFuncs
	var err error
	if funcs.pidInfo, err = purego.Dlsym(purego.RTLD_DEFAULT, "proc_pidinfo"); err != nil {
		return funcs, fmt.Errorf("find proc_pidinfo: %w", err)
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
	size := unsafe.Sizeof(info)
	read, _, errno := purego.SyscallN(funcs.pidInfo, uintptr(pid), pidTaskInfo, 0, uintptr(unsafe.Pointer(&info)), size)
	if int32(read) <= 0 {
		// errno is an int: the rest of the word is not it.
		return Usage{}, fmt.Errorf("read usage of process %d: %w", pid, syscall.Errno(uint32(errno)))
	}
	if uintptr(int32(read)) != size {
		return Usage{}, fmt.Errorf("read usage of process %d: got %d bytes, want %d", pid, int32(read), size)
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
