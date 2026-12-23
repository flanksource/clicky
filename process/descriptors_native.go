//go:build darwin || linux

package process

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"syscall"
)

// Descriptors lists the files and sockets each of pids holds open, by pid, and
// the directory it runs in as "cwd". A pid that is not running, or that this
// user may not inspect, is left out; ReadDescriptors tells the two apart.
func Descriptors(ctx context.Context, pids ...int) (map[int][]Descriptor, error) {
	byPID := make(map[int][]Descriptor, len(pids))
	for _, pid := range pids {
		descriptors, err := ReadDescriptors(ctx, pid)
		if exited(err) || errors.Is(err, os.ErrPermission) {
			continue
		}
		if err != nil {
			return nil, err
		}
		byPID[pid] = descriptors
	}
	return byPID, nil
}

// ReadDescriptors lists the files and sockets pid holds open, and the
// directory it runs in as "cwd". A process this user may not inspect is an
// os.ErrPermission.
func ReadDescriptors(ctx context.Context, pid int) ([]Descriptor, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	descriptors, err := readDescriptors(pid, false)
	if err != nil {
		return nil, fmt.Errorf("list open files of process %d: %w", pid, err)
	}
	return descriptors, nil
}

// OpenFileCount is how many descriptors pid holds open.
func OpenFileCount(ctx context.Context, pid int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	count, err := countDescriptors(pid)
	if err != nil {
		return 0, fmt.Errorf("count open files of process %d: %w", pid, err)
	}
	return count, nil
}

// ListeningPorts is the distinct TCP ports pids listen on, in ascending order.
// Pids that are not running, or that this user may not inspect, add none.
func ListeningPorts(ctx context.Context, pids ...int) ([]int, error) {
	var ports []int
	for _, pid := range pids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sockets, err := readDescriptors(pid, true)
		if exited(err) || errors.Is(err, os.ErrPermission) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("list sockets of process %d: %w", pid, err)
		}
		for _, socket := range sockets {
			if socket.Protocol == "TCP" && socket.IsListening() {
				ports = append(ports, socket.Port)
			}
		}
	}
	slices.Sort(ports)
	return slices.Compact(ports), nil
}

// Listeners finds the processes listening on a TCP port.
func Listeners(ctx context.Context, port int) (Search, error) {
	return search(ctx, func(pid int) ([]Descriptor, error) {
		sockets, err := readDescriptors(pid, true)
		return slices.DeleteFunc(sockets, func(d Descriptor) bool {
			return d.Protocol != "TCP" || !d.IsListening() || d.Port != port
		}), err
	})
}

// Holders finds the processes that hold the file at path open, each with the
// access it opened it with.
func Holders(ctx context.Context, path string) (Search, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Search{}, fmt.Errorf("find holders: %w", err)
	}
	return search(ctx, func(pid int) ([]Descriptor, error) { return heldBy(pid, path, info) })
}

func search(ctx context.Context, match func(pid int) ([]Descriptor, error)) (Search, error) {
	table, err := Table(ctx)
	if err != nil {
		return Search{}, err
	}
	var found Search
	for _, item := range table.All() {
		if err := ctx.Err(); err != nil {
			return Search{}, err
		}
		if item.Status == "zombie" || item.Status == "exiting" {
			continue // it holds nothing any more
		}
		descriptors, err := match(item.PID)
		switch {
		case exited(err):
			continue
		case errors.Is(err, os.ErrPermission):
			found.Unreadable = append(found.Unreadable, item)
			continue
		case err != nil:
			return Search{}, fmt.Errorf("inspect process %d: %w", item.PID, err)
		}
		for _, descriptor := range descriptors {
			found.Holders = append(found.Holders, Holder{Process: item, Descriptor: descriptor})
		}
	}
	return found, nil
}

// exited reports whether err says a process, or a descriptor of it, was gone
// by the time it was read.
func exited(err error) bool {
	return errors.Is(err, syscall.ESRCH) || errors.Is(err, os.ErrNotExist)
}

// fileType is lsof's word for the kind of file mode names.
func fileType(mode uint32) string {
	switch mode & syscall.S_IFMT {
	case syscall.S_IFREG:
		return "REG"
	case syscall.S_IFDIR:
		return "DIR"
	case syscall.S_IFCHR:
		return "CHR"
	case syscall.S_IFBLK:
		return "BLK"
	case syscall.S_IFIFO:
		return "FIFO"
	case syscall.S_IFLNK:
		return "LINK"
	case syscall.S_IFSOCK:
		return "sock"
	}
	return "unknown"
}
