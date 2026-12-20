//go:build linux

package netiface

import (
	"encoding/binary"
	"errors"
	"fmt"
	"syscall"

	"golang.org/x/sys/unix"
)

func pinSocket(fd uintptr, iface Interface, multicast bool) (string, error) {
	ifd := int(fd)
	if multicast {
		ip4 := iface.IP.To4()
		if ip4 == nil {
			return "", fmt.Errorf("pin SSDP socket to %s: interface has no IPv4 address", iface.Name)
		}
		mreq := &unix.IPMreqn{Ifindex: int32(iface.Index)}
		copy(mreq.Address[:], ip4)
		if err := unix.SetsockoptIPMreqn(ifd, unix.IPPROTO_IP, unix.IP_MULTICAST_IF, mreq); err != nil {
			return "", fmt.Errorf("set multicast interface %s: %w", iface.Name, err)
		}
	}
	if err := unix.SetsockoptString(ifd, unix.SOL_SOCKET, unix.SO_BINDTODEVICE, iface.Name); err == nil {
		return "", nil
	} else if !errors.Is(err, unix.EPERM) && !errors.Is(err, unix.EACCES) {
		return "", fmt.Errorf("bind socket to device %s: %w", iface.Name, err)
	}

	// SO_BINDTODEVICE needs CAP_NET_RAW. IP_UNICAST_IF can still pin egress
	// without that privilege.
	if err := setUnicastIf(ifd, iface.Index); err != nil {
		return fmt.Sprintf("could not bind socket to device %s: %v; multicast and local address binding still apply", iface.Name, err), nil
	}
	return "", nil
}

func setUnicastIf(fd, index int) error {
	var raw [4]byte
	binary.BigEndian.PutUint32(raw[:], uint32(index))
	value := int(binary.NativeEndian.Uint32(raw[:]))
	return unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_UNICAST_IF, value)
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
