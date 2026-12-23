//go:build !darwin && !linux

package process

import (
	"context"
	"fmt"
	"time"

	gops "github.com/shirou/gopsutil/v4/process"
)

// Table lists every process on the host: its pid, parent, group where the
// platform has them, and start, and nothing else.
func Table(ctx context.Context) (*Snapshot, error) {
	pids, err := gops.PidsWithContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("read process table: %w", err)
	}
	processes := make([]Process, 0, len(pids))
	for _, pid := range pids {
		handle := &gops.Process{Pid: pid}
		// A process that exited since it was listed, or that hides its parent,
		// has no place in the tree.
		ppid, err := handle.PpidWithContext(ctx)
		if err != nil {
			continue
		}
		item := Process{PID: int(pid), PPID: int(ppid), PGID: processGroup(int(pid)), Status: "active", Active: true}
		if created, err := handle.CreateTimeWithContext(ctx); err == nil {
			started := time.UnixMilli(created).UTC()
			item.StartedAt = &started
		}
		processes = append(processes, item)
	}
	return NewSnapshot(processes), nil
}
