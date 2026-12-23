package process

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"
)

// proc_pidinfo and proc_pidfdinfo flavors, and descriptor kinds, of
// sys/proc_info.h.
const (
	pidListFDs       = 1
	pidVnodePathInfo = 9

	fdVnodeInfo     = 1
	fdVnodePathInfo = 2
	fdSocketInfo    = 3
	fdPipeInfo      = 6

	kindVnode  = 1
	kindSocket = 2
)

// fdKinds are lsof's words for the descriptor kinds with no file type.
var fdKinds = map[uint32]string{
	0: "ATALK", 3: "PSXSHM", 4: "PSXSEM", 5: "KQUEUE", 6: "PIPE", 7: "FSEVENT", 9: "NPOLICY", 10: "CHAN", 11: "NEXUS",
}

const kindPipe = 6

// The sizes of the structs read here and the offsets of the fields taken from
// them. Every field has a fixed width, so arm64 and amd64 lay them out alike.
const (
	fdInfoSize = 8 // struct proc_fdinfo: proc_fd, proc_fdtype

	vnodeInfoSize     = 176  // struct vnode_fdinfo
	vnodePathInfoSize = 1200 // struct vnode_fdinfowithpath
	openFlagsAt       = 0
	vnodeDevAt        = 24
	vnodeModeAt       = 28
	vnodeInodeAt      = 32
	vnodePathAt       = 176

	cwdInfoSize = 2352 // struct proc_vnodepathinfo
	cwdPathAt   = 152
	cwdPathEnd  = 1176

	pipeInfoSize = 184 // struct pipe_fdinfo
	pipePeerAt   = 168

	socketInfoSize   = 792 // struct socket_fdinfo
	socketProtocolAt = 180
	socketFamilyAt   = 184
	remotePortAt     = 264
	localPortAt      = 268
	ipVersionAt      = 288
	remoteAddrAt     = 296
	localAddrAt      = 312
	tcpStateAt       = 344
	unixPeerAt       = 272
	unixPathAt       = 282 // past sun_len and sun_family
	unixPeerPathAt   = 537
	unixPathSize     = 104
)

// openFlags are the FREAD and FWRITE bits of sys/fcntl.h.
const (
	openRead  = 1
	openWrite = 2
)

var tcpStates = []string{
	"CLOSED", "LISTEN", "SYN_SENT", "SYN_RCVD", "ESTABLISHED", "CLOSE_WAIT",
	"FIN_WAIT_1", "CLOSING", "LAST_ACK", "FIN_WAIT_2", "TIME_WAIT",
}

type openFD struct {
	fd   int32
	kind uint32
}

func listFDs(pid int) ([]openFD, error) {
	funcs, err := libproc()
	if err != nil {
		return nil, err
	}
	size, err := funcs.read(funcs.pidInfo, nil, uintptr(pid), pidListFDs, 0)
	if err != nil {
		return nil, err
	}
	for {
		buffer := make([]byte, size+16*fdInfoSize)
		// The sizing call was let in, so failing now means it exited; any other
		// errno is left over from an earlier call, and it has nothing open.
		read, err := funcs.read(funcs.pidInfo, buffer, uintptr(pid), pidListFDs, 0)
		if errors.Is(err, unix.ESRCH) {
			return nil, err
		}
		if read == len(buffer) { // full: it may have opened more
			size *= 2
			continue
		}
		fds := make([]openFD, 0, read/fdInfoSize)
		for at := 0; at+fdInfoSize <= read; at += fdInfoSize {
			fds = append(fds, openFD{fd: int32(binary.NativeEndian.Uint32(buffer[at:])), kind: binary.NativeEndian.Uint32(buffer[at+4:])})
		}
		return fds, nil
	}
}

func countDescriptors(pid int) (int, error) {
	fds, err := listFDs(pid)
	return len(fds), err
}

// readFD reads one struct about fd of pid into a buffer of exactly its size.
// A descriptor closed since it was listed is an os.ErrNotExist.
func readFD(pid int, fd int32, flavor uintptr, size int) ([]byte, error) {
	funcs, err := libproc()
	if err != nil {
		return nil, err
	}
	buffer := make([]byte, size)
	read, err := funcs.read(funcs.pidFDInfo, buffer, uintptr(pid), uintptr(fd), flavor)
	if errors.Is(err, unix.EBADF) || errors.Is(err, unix.ENOENT) {
		return nil, fs.ErrNotExist
	}
	if err != nil {
		return nil, fmt.Errorf("descriptor %d: %w", fd, err)
	}
	if read != size {
		return nil, fmt.Errorf("descriptor %d: got %d bytes, want %d", fd, read, size)
	}
	return buffer, nil
}

func readDescriptors(pid int, socketsOnly bool) ([]Descriptor, error) {
	fds, err := listFDs(pid)
	if err != nil {
		return nil, err
	}
	var descriptors []Descriptor
	if !socketsOnly {
		cwd, err := readCWD(pid)
		if err != nil {
			return nil, err
		}
		descriptors = append(descriptors, cwd)
	}
	for _, open := range fds {
		if socketsOnly && open.kind != kindSocket {
			continue
		}
		descriptor, err := describeFD(pid, open)
		if errors.Is(err, fs.ErrNotExist) {
			continue // closed since it was listed
		}
		if err != nil {
			return nil, err
		}
		descriptors = append(descriptors, descriptor)
	}
	return descriptors, nil
}

func readCWD(pid int) (Descriptor, error) {
	funcs, err := libproc()
	if err != nil {
		return Descriptor{}, err
	}
	buffer := make([]byte, cwdInfoSize)
	read, err := funcs.read(funcs.pidInfo, buffer, uintptr(pid), pidVnodePathInfo, 0)
	if err != nil {
		return Descriptor{}, err
	}
	if read != cwdInfoSize {
		return Descriptor{}, fmt.Errorf("working directory: got %d bytes, want %d", read, cwdInfoSize)
	}
	return Descriptor{FD: "cwd", Type: "DIR", Name: unix.ByteSliceToString(buffer[cwdPathAt:cwdPathEnd])}, nil
}

func describeFD(pid int, open openFD) (Descriptor, error) {
	descriptor := Descriptor{FD: strconv.Itoa(int(open.fd))}
	switch open.kind {
	case kindVnode:
		info, err := readFD(pid, open.fd, fdVnodePathInfo, vnodePathInfoSize)
		if err != nil {
			return descriptor, err
		}
		descriptor.Type = fileType(uint32(binary.NativeEndian.Uint16(info[vnodeModeAt:])))
		descriptor.Name = unix.ByteSliceToString(info[vnodePathAt:])
		descriptor.Access = accessOf(info)
	case kindSocket:
		info, err := readFD(pid, open.fd, fdSocketInfo, socketInfoSize)
		if err != nil {
			return descriptor, err
		}
		descriptor.Access = accessOf(info)
		describeSocket(&descriptor, info)
	case kindPipe:
		info, err := readFD(pid, open.fd, fdPipeInfo, pipeInfoSize)
		if err != nil {
			return descriptor, err
		}
		descriptor.Type, descriptor.Access = fdKinds[kindPipe], accessOf(info)
		descriptor.Name = peerName(info[pipePeerAt:])
	default:
		descriptor.Type = fdKinds[open.kind]
		if descriptor.Type == "" {
			descriptor.Type = "unknown"
		}
	}
	return descriptor, nil
}

func accessOf(info []byte) string {
	switch binary.NativeEndian.Uint32(info[openFlagsAt:]) & (openRead | openWrite) {
	case openRead:
		return AccessRead
	case openWrite:
		return AccessWrite
	case openRead | openWrite:
		return AccessReadWrite
	}
	return ""
}

func peerName(handle []byte) string {
	return fmt.Sprintf("->0x%x", binary.NativeEndian.Uint64(handle))
}

func describeSocket(d *Descriptor, info []byte) {
	switch family := binary.NativeEndian.Uint32(info[socketFamilyAt:]); family {
	case unix.AF_INET, unix.AF_INET6:
		d.Type = "IPv4"
		if family == unix.AF_INET6 {
			d.Type = "IPv6"
		}
		v4 := info[ipVersionAt]&1 != 0
		local, remote := addrPort(info, localAddrAt, localPortAt, v4), addrPort(info, remoteAddrAt, remotePortAt, v4)
		switch protocol := binary.NativeEndian.Uint32(info[socketProtocolAt:]); protocol {
		case unix.IPPROTO_TCP:
			d.Protocol = "TCP"
			if state := binary.NativeEndian.Uint32(info[tcpStateAt:]); int(state) < len(tcpStates) {
				d.State = tcpStates[state]
			}
		case unix.IPPROTO_UDP:
			d.Protocol = "UDP"
		case unix.IPPROTO_ICMP, unix.IPPROTO_ICMPV6:
			d.Protocol = "ICMP"
		default:
			d.Protocol = strconv.Itoa(int(protocol))
		}
		setEndpoints(d, local, remote)
	case unix.AF_UNIX:
		d.Type = "unix"
		if d.Name = unix.ByteSliceToString(info[unixPathAt : unixPathAt+unixPathSize]); d.Name == "" {
			d.Name = unix.ByteSliceToString(info[unixPeerPathAt : unixPeerPathAt+unixPathSize])
		}
		if d.Name == "" {
			d.Name = peerName(info[unixPeerAt:])
		}
	case unix.AF_SYSTEM:
		d.Type = "systm"
	default:
		d.Type = "sock"
	}
}

// addrPort reads an address and its port, which the kernel keeps in network
// order in the low half of an int. An IPv4 address is the last 4 of the 16.
func addrPort(info []byte, addr, port int, v4 bool) netip.AddrPort {
	number := binary.BigEndian.Uint16(info[port:])
	if v4 {
		return netip.AddrPortFrom(netip.AddrFrom4([4]byte(info[addr+12:addr+16])), number)
	}
	return netip.AddrPortFrom(netip.AddrFrom16([16]byte(info[addr:addr+16])), number)
}

// heldBy lists pid's descriptors of the file info describes, matched by
// device and inode so that every name of the file counts.
func heldBy(pid int, path string, info os.FileInfo) ([]Descriptor, error) {
	fds, err := listFDs(pid)
	if err != nil {
		return nil, err
	}
	stat := info.Sys().(*syscall.Stat_t)
	var held []Descriptor
	for _, open := range fds {
		if open.kind != kindVnode {
			continue
		}
		vnode, err := readFD(pid, open.fd, fdVnodeInfo, vnodeInfoSize)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if binary.NativeEndian.Uint32(vnode[vnodeDevAt:]) != uint32(stat.Dev) || binary.NativeEndian.Uint64(vnode[vnodeInodeAt:]) != stat.Ino {
			continue
		}
		held = append(held, Descriptor{
			FD: strconv.Itoa(int(open.fd)), Name: path, Access: accessOf(vnode),
			Type: fileType(uint32(binary.NativeEndian.Uint16(vnode[vnodeModeAt:]))),
		})
	}
	return held, nil
}
