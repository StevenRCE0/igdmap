//go:build linux

package netiface

import (
	"net"
	"testing"

	"golang.org/x/sys/unix"
)

func TestPinUDPSetsMulticastInterface(t *testing.T) {
	iface, err := byIP(net.IPv4(127, 0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: iface.IP, Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	if _, err := PinUDP(conn, iface); err != nil {
		t.Fatal(err)
	}

	raw, err := conn.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var addr [4]byte
	var sockErr error
	if err := raw.Control(func(fd uintptr) {
		addr, sockErr = unix.GetsockoptInet4Addr(int(fd), unix.IPPROTO_IP, unix.IP_MULTICAST_IF)
	}); err != nil {
		t.Fatal(err)
	}
	if sockErr != nil {
		t.Fatal(sockErr)
	}
	got := net.IPv4(addr[0], addr[1], addr[2], addr[3])
	if !got.Equal(iface.IP.To4()) {
		t.Fatalf("multicast interface %s, want %s", got, iface.IP)
	}
}
