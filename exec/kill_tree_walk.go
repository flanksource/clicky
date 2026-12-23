package exec

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	clickyprocess "github.com/flanksource/clicky/process"
	"github.com/shirou/gopsutil/v4/process"
)

// killTreeByWalk SIGKILLs pid and every descendant discovered from a process
// table snapshot. Runs the walk twice with a brief pause so children spawned
// during the first pass are also caught. Racy by nature — prefer
// WithProcessGroup() + the atomic pgid kill when available.
func killTreeByWalk(root int) error {
	var failures []error
	for pass := 0; pass < 2; pass++ {
		processes, err := collectDescendants(root)
		if err != nil {
			failures = append(failures, err)
			processes = []clickyprocess.Process{{PID: root}}
		}
		// Kill deepest first so short-lived parents can't respawn their
		// children before we reach the leaves.
		for _, item := range slices.Backward(processes) {
			if proc, err := process.NewProcess(int32(item.PID)); err == nil {
				_ = proc.Kill()
			}
		}
		if pass == 0 {
			time.Sleep(200 * time.Millisecond)
		}
	}
	return errors.Join(failures...)
}

// collectDescendants is root and every process under it, parents before their
// children, from one read of the process table.
func collectDescendants(root int) ([]clickyprocess.Process, error) {
	table, err := clickyprocess.Table(context.Background())
	if err != nil {
		return nil, fmt.Errorf("enumerate descendants of %d: %w", root, err)
	}
	return table.Subtree(root), nil
}
