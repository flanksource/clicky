package process

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// tcpStates are the kernel's TCP states, numbered from 1.
var tcpStates = []string{
	"", "ESTABLISHED", "SYN_SENT", "SYN_RECV", "FIN_WAIT1", "FIN_WAIT2", "TIME_WAIT",
	"CLOSE", "CLOSE_WAIT", "LAST_ACK", "LISTEN", "CLOSING", "SYN_RECV",
}

func procPath(pid int, parts ...string) string {
	return "/proc/" + strconv.Itoa(pid) + "/" + strings.Join(parts, "/")
}

func countDescriptors(pid int) (int, error) {
	entries, err := os.ReadDir(procPath(pid, "fd"))
	return len(entries), err
}

func readDescriptors(pid int, socketsOnly bool) ([]Descriptor, error) {
	entries, err := os.ReadDir(procPath(pid, "fd"))
	if err != nil {
		return nil, err
	}
	var descriptors []Descriptor
	if !socketsOnly {
		cwd, err := os.Readlink(procPath(pid, "cwd"))
		if err != nil {
			return nil, err
		}
		descriptors = append(descriptors, Descriptor{FD: "cwd", Type: "DIR", Name: cwd})
	}
	var sockets map[string]Descriptor
	for _, entry := range entries {
		path := procPath(pid, "fd", entry.Name())
		name, err := os.Readlink(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue // closed since it was listed
		}
		if err != nil {
			return nil, err
		}
		inode, isSocket := strings.CutPrefix(name, "socket:[")
		if socketsOnly && !isSocket {
			continue
		}
		descriptor := Descriptor{Name: name, Type: "sock"}
		if isSocket {
			if sockets == nil {
				if sockets, err = readSockets(pid, socketsOnly); err != nil {
					return nil, err
				}
			}
			if socket, ok := sockets[strings.TrimSuffix(inode, "]")]; ok {
				descriptor = socket
			}
		} else if descriptor.Type, err = linkType(path, name); err != nil {
			continue
		}
		descriptor.FD = entry.Name()
		if descriptor.Access, err = linkAccess(path); err != nil {
			continue
		}
		descriptors = append(descriptors, descriptor)
	}
	return descriptors, nil
}

// linkType is the kind of file a /proc/<pid>/fd link names, which may have
// been deleted or never had a path.
func linkType(path, name string) (string, error) {
	if strings.HasPrefix(name, "anon_inode:") {
		return "a_inode", nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	return fileType(info.Sys().(*syscall.Stat_t).Mode), nil
}

// linkAccess is what a descriptor was opened for: its /proc link has the
// owner's read and write bits set to match.
func linkAccess(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	switch info.Mode().Perm() & 0o600 {
	case 0o400:
		return AccessRead, nil
	case 0o200:
		return AccessWrite, nil
	case 0o600:
		return AccessReadWrite, nil
	}
	return "", nil
}

// readSockets lists the sockets of pid's network namespace by inode, only the
// TCP ones when tcpOnly.
func readSockets(pid int, tcpOnly bool) (map[string]Descriptor, error) {
	sockets := map[string]Descriptor{}
	tables := []struct{ file, kind, protocol string }{
		{"tcp", "IPv4", "TCP"}, {"tcp6", "IPv6", "TCP"}, {"udp", "IPv4", "UDP"}, {"udp6", "IPv6", "UDP"},
	}
	if tcpOnly {
		tables = tables[:2]
	}
	for _, table := range tables {
		data, err := os.ReadFile(procPath(pid, "net", table.file))
		if errors.Is(err, fs.ErrNotExist) && strings.HasSuffix(table.file, "6") {
			continue // the kernel has no IPv6
		}
		if err != nil {
			return nil, err
		}
		if err := parseInetSockets(string(data), Descriptor{Type: table.kind, Protocol: table.protocol}, sockets); err != nil {
			return nil, fmt.Errorf("%s sockets: %w", table.file, err)
		}
	}
	if tcpOnly {
		return sockets, nil
	}
	data, err := os.ReadFile(procPath(pid, "net", "unix"))
	if err != nil {
		return nil, err
	}
	parseUnixSockets(string(data), sockets)
	return sockets, nil
}

// parseInetSockets adds each socket of a /proc/net/{tcp,udp} table to sockets
// by its inode, as a copy of kind.
func parseInetSockets(table string, kind Descriptor, sockets map[string]Descriptor) error {
	_, rows, _ := strings.Cut(table, "\n")
	for row := range strings.Lines(rows) {
		// sl local remote state queues timer retransmits uid timeout inode
		fields := strings.Fields(row)
		if len(fields) < 10 {
			return fmt.Errorf("row has %d fields, want at least 10: %q", len(fields), row)
		}
		local, localErr := parseHexAddr(fields[1])
		remote, remoteErr := parseHexAddr(fields[2])
		state, stateErr := strconv.ParseUint(fields[3], 16, 8)
		if err := errors.Join(localErr, remoteErr, stateErr); err != nil {
			return fmt.Errorf("row %q: %w", row, err)
		}
		socket := kind
		if kind.Protocol == "TCP" && int(state) < len(tcpStates) {
			socket.State = tcpStates[state]
		}
		setEndpoints(&socket, local, remote)
		sockets[fields[9]] = socket
	}
	return nil
}

// parseHexAddr reads ADDRESS:PORT, where the address is 32-bit words in the
// host's byte order.
func parseHexAddr(value string) (netip.AddrPort, error) {
	address, port, _ := strings.Cut(value, ":")
	raw, err := hex.DecodeString(address)
	if err != nil || (len(raw) != 4 && len(raw) != 16) {
		return netip.AddrPort{}, fmt.Errorf("address %q is not 4 or 16 bytes of hex", value)
	}
	number, err := strconv.ParseUint(port, 16, 16)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("port of %q: %w", value, err)
	}
	for at := 0; at < len(raw); at += 4 {
		binary.NativeEndian.PutUint32(raw[at:], binary.BigEndian.Uint32(raw[at:]))
	}
	parsed, _ := netip.AddrFromSlice(raw)
	return netip.AddrPortFrom(parsed.Unmap(), uint16(number)), nil
}

// parseUnixSockets adds each socket of /proc/net/unix to sockets by its inode.
func parseUnixSockets(table string, sockets map[string]Descriptor) {
	_, rows, _ := strings.Cut(table, "\n")
	for row := range strings.Lines(rows) {
		// address refcount protocol flags type state inode [path]
		fields := strings.Fields(row)
		if len(fields) < 7 {
			continue
		}
		name := "socket:[" + fields[6] + "]"
		if len(fields) > 7 {
			name = strings.Join(fields[7:], " ")
		}
		sockets[fields[6]] = Descriptor{Type: "unix", Name: name}
	}
}

// heldBy lists pid's descriptors of the file info describes, matched by
// device and inode so that every name of the file counts.
func heldBy(pid int, path string, info os.FileInfo) ([]Descriptor, error) {
	entries, err := os.ReadDir(procPath(pid, "fd"))
	if err != nil {
		return nil, err
	}
	var held []Descriptor
	for _, entry := range entries {
		link := procPath(pid, "fd", entry.Name())
		open, err := os.Stat(link)
		if err != nil || !os.SameFile(open, info) {
			continue // closed since it was listed, or a file with no path
		}
		access, err := linkAccess(link)
		if err != nil {
			continue
		}
		held = append(held, Descriptor{
			FD: entry.Name(), Name: path, Access: access, Type: fileType(open.Sys().(*syscall.Stat_t).Mode),
		})
	}
	return held, nil
}
