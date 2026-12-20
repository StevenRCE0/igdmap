//go:build windows

package netiface

import (
	"encoding/binary"
	"fmt"

	"golang.org/x/sys/windows"
)

// IP_UNICAST_IF is not exported by every x/sys/windows release.
const ipUnicastIf = 31

func pinSocket(fd uintptr, iface Interface, multicast bool) (string, error) {
	handle := windows.Handle(fd)
	// Windows expects the IPv4 interface index in network byte order.
	var idx [4]byte
	binary.BigEndian.PutUint32(idx[:], uint32(iface.Index))
	if err := windows.Setsockopt(handle, windows.IPPROTO_IP, ipUnicastIf, &idx[0], int32(len(idx))); err != nil {
		return "", fmt.Errorf("bind socket to interface %s: %w", iface.Name, err)
	}
	if multicast {
		ip4 := iface.IP.To4()
		if ip4 == nil {
			return "", fmt.Errorf("pin SSDP socket to %s: interface has no IPv4 address", iface.Name)
		}
		var addr [4]byte
		copy(addr[:], ip4)
		if err := windows.SetsockoptInet4Addr(handle, windows.IPPROTO_IP, windows.IP_MULTICAST_IF, addr); err != nil {
			return "", fmt.Errorf("set multicast interface %s: %w", iface.Name, err)
		}
	}
	return "", nil
}

// ProbePin checks that iface can be pinned before an HTTP client is used.
func ProbePin(iface Interface) (PinResult, error) {
	resolved, err := ResolvePin(iface)
	if err != nil {
		return PinResult{}, err
	}
	fd, err := windows.Socket(windows.AF_INET, windows.SOCK_STREAM, windows.IPPROTO_TCP)
	if err != nil {
		return PinResult{}, fmt.Errorf("pin HTTP socket to %s: %w", resolved.Name, err)
	}
	defer windows.Closesocket(fd)
	warning, err := pinSocket(uintptr(fd), resolved, false)
	if err != nil {
		return PinResult{}, err
	}
	return PinResult{Interface: resolved, Warning: warning}, nil
}
