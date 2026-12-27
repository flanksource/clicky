//go:build linux

package process

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	gops "github.com/shirou/gopsutil/v4/process"
)

// refineCPUTimes replaces each listed process's CPU time, which linux ps
// prints in whole seconds, with the clock-tick figure from /proc/<pid>/stat:
// a rate over a few seconds would otherwise read 0% or 100% by where the
// second boundaries fall. A process that exited after ps listed it keeps the
// figure ps listed; it has no later sample to be rated against.
func (s *Snapshot) refineCPUTimes(ctx context.Context) error {
	return s.setCPUTimes(ctx, readCPUTime)
}

func (s *Snapshot) setCPUTimes(ctx context.Context, read func(context.Context, int) (time.Duration, error)) error {
	for pid, item := range s.processes {
		cpuTime, err := read(ctx, pid)
		if errors.Is(err, gops.ErrorProcessNotRunning) || exited(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read cpu time of process %d: %w", pid, err)
		}
		item.CPUTime = cpuTime
		s.processes[pid] = item
	}
	return nil
}

func readCPUTime(ctx context.Context, pid int) (time.Duration, error) {
	if pid > math.MaxInt32 {
		return 0, fmt.Errorf("pid %d exceeds the int32 range /proc pids fit in", pid)
	}
	handle, err := gops.NewProcessWithContext(ctx, int32(pid))
	if err != nil {
		return 0, err
	}
	times, err := handle.TimesWithContext(ctx)
	if err != nil {
		return 0, err
	}
	return time.Duration((times.User + times.System) * float64(time.Second)), nil
}
