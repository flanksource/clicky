package process

import (
	"context"
	"net/netip"
	"strconv"
)

// What a descriptor was opened for, in lsof's letters.
const (
	AccessRead      = "r"
	AccessWrite     = "w"
	AccessReadWrite = "u"
)

// Descriptor is one file a process holds open, in lsof's words: a regular
// file, directory, device, pipe or socket. Internet sockets carry their
// protocol, TCP state and endpoints. Access is what it was opened for, empty
// when that is unknown.
type Descriptor struct {
	FD         string `json:"fd"`
	Type       string `json:"type"`
	Name       string `json:"name"`
	Access     string `json:"access,omitempty"`
	Protocol   string `json:"protocol,omitempty"`
	State      string `json:"state,omitempty"`
	LocalAddr  string `json:"localAddr,omitempty"`
	RemoteAddr string `json:"remoteAddr,omitempty"`
	Port       int    `json:"port,omitempty"`
}

// Holder is a process and the descriptor it was found by.
type Holder struct {
	Process    Process    `json:"process"`
	Descriptor Descriptor `json:"descriptor"`
}

// Search is what looking through every process on the host found. Unreadable
// are those this user may not inspect: any of them may match too. A process
// the system does not even list, as linux does under hidepid=2, is in neither.
type Search struct {
	Holders    []Holder  `json:"holders,omitempty"`
	Unreadable []Process `json:"unreadable,omitempty"`
}

// IsSocket reports whether d is an internet or unix-domain socket.
func (d Descriptor) IsSocket() bool {
	switch d.Type {
	case "IPv4", "IPv6", "unix", "sock":
		return true
	}
	return false
}

// IsListening reports whether d accepts traffic on its port: a listening TCP
// socket, or a UDP socket bound without a peer.
func (d Descriptor) IsListening() bool {
	switch d.Protocol {
	case "TCP":
		return d.State == "LISTEN"
	case "UDP":
		return d.RemoteAddr == "" && d.Port != 0
	}
	return false
}

// IsConnected reports whether d is a TCP or UDP socket with a peer.
func (d Descriptor) IsConnected() bool {
	return (d.Protocol == "TCP" || d.Protocol == "UDP") && d.RemoteAddr != ""
}

// Environment is pid's environment as the kernel reports it, limited to the
// keys and prefixes options name; no keys and no prefixes is all of it.
func Environment(ctx context.Context, pid int, options EnvironmentOptions) (map[string]string, error) {
	entries, err := readEnvironment(ctx, pid)
	if err != nil {
		return nil, err
	}
	return filterEnvironment(entries, options), nil
}

// setEndpoints names an internet socket by its endpoints. A remote of no
// address and no port is no peer.
func setEndpoints(d *Descriptor, local, remote netip.AddrPort) {
	d.LocalAddr, d.Port = endpoint(local), int(local.Port())
	d.Name = d.LocalAddr
	if remote.Port() != 0 || !remote.Addr().IsUnspecified() {
		d.RemoteAddr = endpoint(remote)
		d.Name += "->" + d.RemoteAddr
	}
}

// endpoint writes an address and port as lsof does, with * for any.
func endpoint(addr netip.AddrPort) string {
	host, port := "*", "*"
	if !addr.Addr().IsUnspecified() {
		host = addr.Addr().String()
		if addr.Addr().Is6() {
			host = "[" + host + "]"
		}
	}
	if addr.Port() != 0 {
		port = strconv.Itoa(int(addr.Port()))
	}
	return host + ":" + port
}
