package exec

import (
	"context"
	"errors"

	clickyprocess "github.com/flanksource/clicky/process"
)

// ListeningPorts returns the distinct TCP ports the process group led by pgid is
// listening on, in ascending order. WithProcessGroup() puts each supervised
// process in its own group whose id equals the leader pid, so passing the leader
// pid as pgid captures listeners opened by the process and any child it forked
// (e.g. `npm run dev` → node).
//
// Detection is advisory: a platform that cannot inspect sockets is (nil, nil), so
// callers degrade to "no ports detected".
func ListeningPorts(pgid int) ([]int, error) {
	if pgid <= 0 {
		return nil, nil
	}
	table, err := clickyprocess.Table(context.Background())
	if err != nil {
		return nil, err
	}
	return listeningPorts(table.Group(pgid))
}

func listeningPorts(processes []clickyprocess.Process) ([]int, error) {
	pids := make([]int, 0, len(processes))
	for _, item := range processes {
		pids = append(pids, item.PID)
	}
	ports, err := clickyprocess.ListeningPorts(context.Background(), pids...)
	if errors.Is(err, errors.ErrUnsupported) {
		return nil, nil
	}
	return ports, err
}
