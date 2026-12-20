package netiface

import (
	"fmt"
	"net"
	"strings"
	"syscall"
)

// PinResult describes how a socket was attached to an interface.
type PinResult struct {
	Interface Interface
	Warning   string
}

// ResolvePin fills in the interface index and name needed to pin a socket.
func ResolvePin(iface Interface) (Interface, error) {
	if iface.Index > 0 && strings.TrimSpace(iface.Name) != "" && iface.IP != nil {
		return iface, nil
	}
	if strings.TrimSpace(iface.Name) != "" {
		got, err := byName(iface.Name)
		if err == nil {
			if iface.IP != nil {
				got.IP = iface.IP
			}
			return got, nil
		}
		if iface.IP == nil {
			return Interface{}, err
		}
	}
	if iface.IP != nil {
		return byIP(iface.IP)
	}
	return Interface{}, fmt.Errorf("could not resolve interface %q for socket pinning", iface.Name)
}

// PinUDP pins an SSDP socket to iface and sets the outgoing multicast interface.
// A non-empty warning means a best-effort device bind was skipped, for example
// because Linux SO_BINDTODEVICE is not permitted.
func PinUDP(conn *net.UDPConn, iface Interface) (PinResult, error) {
	resolved, err := ResolvePin(iface)
	if err != nil {
		return PinResult{}, err
	}
	raw, err := conn.SyscallConn()
	if err != nil {
		return PinResult{}, fmt.Errorf("pin SSDP socket to %s: %w", resolved.Name, err)
	}
	var warning string
	var pinErr error
	ctrlErr := raw.Control(func(fd uintptr) {
		warning, pinErr = pinSocket(fd, resolved, true)
	})
	if ctrlErr != nil {
		return PinResult{}, fmt.Errorf("pin SSDP socket to %s: %w", resolved.Name, ctrlErr)
	}
	if pinErr != nil {
		return PinResult{}, pinErr
	}
	return PinResult{Interface: resolved, Warning: warning}, nil
}

// PinTCP pins a connected or connecting TCP socket to iface.
func PinTCP(raw syscall.RawConn, iface Interface) (string, error) {
	resolved, err := ResolvePin(iface)
	if err != nil {
		return "", err
	}
	var warning string
	var pinErr error
	ctrlErr := raw.Control(func(fd uintptr) {
		warning, pinErr = pinSocket(fd, resolved, false)
	})
	if ctrlErr != nil {
		return "", fmt.Errorf("pin HTTP socket to %s: %w", resolved.Name, ctrlErr)
	}
	if pinErr != nil {
		return "", pinErr
	}
	return warning, nil
}
