//go:build !linux && !darwin && !windows

package netiface

import (
	"fmt"
	"syscall"
)

func pinSocket(fd uintptr, iface Interface, multicast bool) (string, error) {
	return "", fmt.Errorf("socket pinning to interface %s is not supported on this platform", iface.Name)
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
