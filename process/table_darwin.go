package process

import (
	"context"
	"fmt"
	"time"

	"golang.org/x/sys/unix"
)

// p_stat and p_flag values of sys/proc.h.
const (
	darwinStopped = 4
	darwinZombie  = 5
	darwinExiting = 0x2000
)

// Table lists every process on the host from one kern.proc.all sysctl: its
// pid, parent, group, owner, start, short name and status, and nothing else.
// It needs no permission over the processes it lists. The kernel marks a
// sleeping process runnable here, so a live one is always "active".
func Table(ctx context.Context) (*Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	entries, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, fmt.Errorf("read process table: %w", err)
	}
	processes := make([]Process, 0, len(entries))
	for _, entry := range entries {
		started := time.Unix(entry.Proc.P_starttime.Unix()).UTC()
		item := Process{
			PID: int(entry.Proc.P_pid), PPID: int(entry.Eproc.Ppid), PGID: int(entry.Eproc.Pgid),
			UID: int(entry.Eproc.Ucred.Uid), Name: unix.ByteSliceToString(entry.Proc.P_comm[:]),
			Status: "active", Active: true, StartedAt: &started,
		}
		switch {
		case entry.Proc.P_stat == darwinZombie:
			item.Status, item.Active = "zombie", false
		case entry.Proc.P_flag&darwinExiting != 0:
			item.Status, item.Active = "exiting", false
		case entry.Proc.P_stat == darwinStopped:
			item.Status, item.Active = "stopped", false
		}
		processes = append(processes, item)
	}
	return NewSnapshot(processes), nil
}
