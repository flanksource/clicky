package exec

import (
	"context"
	"errors"

	clickyprocess "github.com/flanksource/clicky/process"
)

// openFilesByPid returns the open-file count per pid, nil where the platform
// cannot report them. A pid that exited, or that this user may not inspect, is
// left out: its count is unknown, not zero.
func openFilesByPid(pids []int32) map[int32]int {
	counts := make(map[int32]int, len(pids))
	for _, pid := range pids {
		count, err := clickyprocess.OpenFileCount(context.Background(), int(pid))
		if errors.Is(err, errors.ErrUnsupported) {
			return nil
		}
		if err == nil {
			counts[pid] = count
		}
	}
	return counts
}
