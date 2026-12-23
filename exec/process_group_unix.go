//go:build !windows

package exec

import (
	"errors"
	"os/exec"
	"slices"
	"syscall"
)

// applyProcessGroup makes the child lead its own process group. By default it
// also leads a new session (Setsid), leaving it without a controlling terminal
// so no descendant can tcsetpgrp itself into the caller's terminal foreground;
// keepTerminal keeps it in the caller's session (Setpgid only). Either way the
// child's pgid equals its pid, which terminateTree/killTree rely on.
func applyProcessGroup(cmd *exec.Cmd, newPG, keepTerminal bool) {
	if !newPG {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	if keepTerminal {
		cmd.SysProcAttr.Setpgid = true
		return
	}
	cmd.SysProcAttr.Setsid = true
}

// terminateTree asks the process tree to exit gracefully (SIGTERM). With a
// process group the signal reaches the whole group atomically (negative pid =
// pgid); otherwise it signals just the leader. Callers escalate to killTree
// (SIGKILL) if the tree doesn't exit within a grace window.
func terminateTree(pid int, hasProcessGroup bool) error {
	if pid <= 0 {
		return nil
	}
	target := pid
	if hasProcessGroup {
		target = -pid
	}
	if err := syscall.Kill(target, syscall.SIGTERM); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return nil // already gone
		}
		return err
	}
	return nil
}

func killTree(pid int, hasProcessGroup bool) error {
	if pid <= 0 {
		return nil
	}
	if hasProcessGroup {
		// Stop the owner before enumerating descendants that started their own
		// groups (for example a renderer's plugin and OpenSCAD processes).
		if err := syscall.Kill(-pid, syscall.SIGSTOP); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
		var failures []error
		processes, err := collectDescendants(pid)
		if err != nil {
			failures = append(failures, err)
		}
		for _, item := range slices.Backward(processes) {
			child := item.PID
			if child == pid {
				continue
			}
			target := child
			if group, err := syscall.Getpgid(child); err == nil && group == child {
				target = -child
			}
			if err := syscall.Kill(target, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
				failures = append(failures, err)
			}
		}
		// Atomic: SIGKILL every process in the group. Negative pid means pgid.
		if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil {
			if errors.Is(err, syscall.ESRCH) {
				// Already gone — not an error.
				return errors.Join(failures...)
			}
			return err
		}
		return errors.Join(failures...)
	}
	// Fallback: racy descendant walk via gopsutil. Kept minimal — callers
	// should prefer WithProcessGroup() for reliable tree kills.
	return killTreeByWalk(pid)
}
