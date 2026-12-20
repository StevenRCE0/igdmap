package netiface

import (
	"net"
	"testing"
)

func TestPinUDPLoopback(t *testing.T) {
	iface, err := ResolvePin(Interface{Name: "lo", IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		ifaces, listErr := net.Interfaces()
		if listErr != nil {
			t.Fatal(err)
		}
		found := false
		for _, ifi := range ifaces {
			if ifi.Flags&net.FlagLoopback == 0 {
				continue
			}
			got, convErr := fromNetInterface(&ifi)
			if convErr != nil {
				continue
			}
			iface = got
			found = true
			break
		}
		if !found {
			t.Fatal(err)
		}
	}

	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: iface.IP, Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	pin, err := PinUDP(conn, iface)
	if err != nil {
		t.Fatal(err)
	}
	if pin.Interface.Index == 0 || pin.Interface.Name == "" {
		t.Fatalf("pin result %+v", pin)
	}
}

func TestProbePinLoopback(t *testing.T) {
	iface, err := byIP(net.IPv4(127, 0, 0, 1))
	if err != nil {
		t.Skip(err)
	}
	pin, err := ProbePin(iface)
	if err != nil {
		t.Fatal(err)
	}
	if pin.Interface.Name == "" {
		t.Fatalf("pin result %+v", pin)
	}
}
