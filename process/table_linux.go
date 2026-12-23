package process

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// userHZ is the clock /proc reports ticks in: 100 on every architecture Go
// supports, whatever the kernel's own HZ.
const userHZ = 100

// Table lists every process on the host from /proc/<pid>/stat: its pid,
// parent, group, owner, start, short name and status, and nothing else. It
// needs no permission over the processes it lists.
func Table(ctx context.Context) (*Snapshot, error) {
	boot, err := bootTime()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, fmt.Errorf("read process table: %w", err)
	}
	var processes []Process
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		path := "/proc/" + entry.Name()
		stat, err := os.ReadFile(path + "/stat")
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read process table: %w", err)
		}
		item, err := parseStat(stat, boot)
		if err != nil {
			return nil, fmt.Errorf("process %d: %w", pid, err)
		}
		owner, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("owner of process %d: %w", pid, err)
		}
		item.UID = int(owner.Sys().(*syscall.Stat_t).Uid)
		processes = append(processes, item)
	}
	return NewSnapshot(processes), nil
}

// parseStat reads a /proc/<pid>/stat line. The name is in parentheses and may
// itself hold spaces and parentheses, so the fields are counted after the last.
func parseStat(stat []byte, boot time.Time) (Process, error) {
	open, end := bytes.IndexByte(stat, '('), bytes.LastIndexByte(stat, ')')
	if open < 1 || end < open {
		return Process{}, fmt.Errorf("stat %q names no command", stat)
	}
	fields := strings.Fields(string(stat[end+1:]))
	// state is field 3 of the line, and starttime field 22.
	if len(fields) < 20 {
		return Process{}, fmt.Errorf("stat has %d fields after its command, want at least 20", len(fields))
	}
	pid, pidErr := strconv.Atoi(strings.TrimSpace(string(stat[:open])))
	ppid, ppidErr := strconv.Atoi(fields[1])
	pgid, pgidErr := strconv.Atoi(fields[2])
	ticks, ticksErr := strconv.ParseInt(fields[19], 10, 64)
	if err := errors.Join(pidErr, ppidErr, pgidErr, ticksErr); err != nil {
		return Process{}, fmt.Errorf("stat %q: %w", stat, err)
	}
	status, active := processStatus(fields[0])
	started := boot.Add(time.Duration(ticks) * (time.Second / userHZ))
	return Process{
		PID: pid, PPID: ppid, PGID: pgid, Name: string(stat[open+1 : end]),
		Status: status, Active: active, StartedAt: &started,
	}, nil
}

func bootTime() (time.Time, error) {
	stat, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}, fmt.Errorf("read boot time: %w", err)
	}
	for line := range strings.Lines(string(stat)) {
		value, found := strings.CutPrefix(line, "btime ")
		if !found {
			continue
		}
		seconds, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return time.Time{}, fmt.Errorf("read boot time: %w", err)
		}
		return time.Unix(seconds, 0).UTC(), nil
	}
	return time.Time{}, errors.New("read boot time: /proc/stat has no btime")
}
