//go:build darwin

package netiface

import (
	"fmt"
	"syscall"

	"golang.org/x/sys/unix"
)

func pinSocket(fd uintptr, iface Interface, multicast bool) (string, error) {
	ifd := int(fd)
	if err := unix.SetsockoptInt(ifd, unix.IPPROTO_IP, unix.IP_BOUND_IF, iface.Index); err != nil {
		return "", fmt.Errorf("bind socket to interface %s: %w", iface.Name, err)
	}
	if multicast {
		ip4 := iface.IP.To4()
		if ip4 == nil {
			return "", fmt.Errorf("pin SSDP socket to %s: interface has no IPv4 address", iface.Name)
		}
		var addr [4]byte
		copy(addr[:], ip4)
		if err := unix.SetsockoptInet4Addr(ifd, unix.IPPROTO_IP, unix.IP_MULTICAST_IF, addr); err != nil {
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
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err != nil {
		return PinResult{}, fmt.Errorf("pin HTTP socket to %s: %w", resolved.Name, err)
	}
	defer syscall.Close(fd)
	warning, err := pinSocket(uintptr(fd), resolved, false)
	if err != nil {
		return PinResult{}, err
	}
	return PinResult{Interface: resolved, Warning: warning}, nil
}
