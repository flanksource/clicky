//go:build !darwin

package process

import (
	"context"
	"fmt"
	"strings"
	"time"

	gops "github.com/shirou/gopsutil/v4/process"
)

// ReadUsage is what pid uses now, or why that could not be read: never a
// usage of zero in place of an error.
func ReadUsage(ctx context.Context, pid int) (Usage, error) {
	handle := &gops.Process{Pid: int32(pid)}
	times, err := handle.TimesWithContext(ctx)
	if err != nil {
		return Usage{}, fmt.Errorf("read cpu time of process %d: %w", pid, err)
	}
	memory, err := handle.MemoryInfoWithContext(ctx)
	if err != nil {
		return Usage{}, fmt.Errorf("read memory of process %d: %w", pid, err)
	}
	usage := Usage{
		CPUTime:  time.Duration((times.User + times.System) * float64(time.Second)),
		RSSBytes: memory.RSS, VMSBytes: memory.VMS,
	}
	// Windows reports no state.
	if state, err := handle.StatusWithContext(ctx); err == nil {
		usage.State = strings.Join(state, ",")
	}
	return usage, nil
}
