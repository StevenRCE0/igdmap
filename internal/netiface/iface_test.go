package netiface

import (
	"bufio"
	"net"
	"strings"
	"testing"
)

func TestParseProcNetRoute(t *testing.T) {
	input := `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
eth0	00000000	0101A8C0	0003	0	0	100	00000000	0	0	0
eth0	0001A8C0	00000000	0001	0	0	100	00FFFFFF	0	0	0
wlan0	00000000	0102A8C0	0003	0	0	600	00000000	0	0	0
docker0	000011AC	00000000	0001	0	0	0	0000FFFF	0	0	0
`
	names, err := parseProcNetRoute(bufio.NewScanner(strings.NewReader(input)))
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[0] != "eth0" || names[1] != "wlan0" {
		t.Fatalf("names %v", names)
	}
}

func TestParseDarwinRouteGet(t *testing.T) {
	out := []byte(`   route to: default
destination: default
       mask: default
    gateway: 192.168.1.1
  interface: en0
      flags: <UP,GATEWAY,DONE,STATIC,PRCLONING>
`)
	names := parseDarwinRouteGet(out)
	if len(names) != 1 || names[0] != "en0" {
		t.Fatalf("names %v", names)
	}
}

func TestParseWindowsRoutePrint(t *testing.T) {
	out := []byte(`
IPv4 Route Table
===========================================================================
Active Routes:
Network Destination        Netmask          Gateway       Interface  Metric
          0.0.0.0          0.0.0.0      192.168.1.1     192.168.1.5     25
          0.0.0.0          0.0.0.0         10.0.0.1        10.0.0.8     50
        127.0.0.0        255.0.0.0         On-link         127.0.0.1    331
`)
	names := parseWindowsRoutePrint(out)
	if len(names) != 2 || names[0] != "192.168.1.5" || names[1] != "10.0.0.8" {
		t.Fatalf("names %v", names)
	}
}

func TestLocalIPv4Loopback(t *testing.T) {
	ip, err := LocalIPv4("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if ip != "127.0.0.1" {
		t.Fatalf("ip %q", ip)
	}
}

func TestTargetIPv4PrefersInterfaceThenDiscovery(t *testing.T) {
	ip, err := TargetIPv4("127.0.0.1", "192.168.1.10")
	if err != nil {
		t.Fatal(err)
	}
	if ip != "127.0.0.1" {
		t.Fatalf("explicit interface should win, got %q", ip)
	}

	ip, err = TargetIPv4("", "192.168.1.10")
	if err != nil {
		t.Fatal(err)
	}
	if ip != "192.168.1.10" {
		t.Fatalf("discovered ip %q", ip)
	}

	_, err = TargetIPv4("definitely-not-an-iface", "")
	if err == nil {
		t.Fatal("expected error for unknown interface")
	}
}

func TestResolveLoopbackByAddress(t *testing.T) {
	ifaces, err := Resolve("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if len(ifaces) != 1 || ifaces[0].IP.String() != "127.0.0.1" {
		t.Fatalf("got %+v", ifaces)
	}
}

func TestResolveUnknownInterface(t *testing.T) {
	_, err := Resolve("definitely-not-an-iface")
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestDefaultInterfaces(t *testing.T) {
	ifaces, err := DefaultInterfaces()
	if err != nil {
		t.Fatal(err)
	}
	if len(ifaces) == 0 {
		t.Fatal("expected at least one interface")
	}
}

func TestIsTunnel(t *testing.T) {
	cases := []struct {
		iface Interface
		want  bool
	}{
		{Interface{Name: "bridge1", Flags: net.FlagUp | net.FlagBroadcast}, false},
		{Interface{Name: "en0", Flags: net.FlagUp | net.FlagBroadcast}, false},
		{Interface{Name: "wlan0", Flags: net.FlagUp | net.FlagBroadcast}, false},
		{Interface{Name: "utun7", Flags: net.FlagUp | net.FlagPointToPoint}, true},
		{Interface{Name: "tun0", Flags: net.FlagUp}, true},
		{Interface{Name: "wg0", Flags: net.FlagUp}, true},
		{Interface{Name: "ppp0", Flags: net.FlagUp | net.FlagPointToPoint}, true},
	}
	for _, tc := range cases {
		if got := IsTunnel(tc.iface); got != tc.want {
			t.Fatalf("%s tunnel=%v want %v", tc.iface.Name, got, tc.want)
		}
	}
}

func TestSelectDefaultInterfacesPrefersLANWhenDefaultIsTunnel(t *testing.T) {
	tunnel := Interface{Name: "utun7", IP: net.IPv4(198, 18, 0, 1), Flags: net.FlagUp | net.FlagPointToPoint}
	lan := Interface{Name: "bridge1", IP: net.IPv4(192, 168, 18, 128), Flags: net.FlagUp | net.FlagBroadcast}
	got := selectDefaultInterfaces([]Interface{tunnel}, []Interface{tunnel, lan})
	if len(got) != 1 || got[0].Name != "bridge1" {
		t.Fatalf("got %+v", got)
	}

	kept := selectDefaultInterfaces([]Interface{lan}, []Interface{tunnel, lan})
	if len(kept) != 1 || kept[0].Name != "bridge1" {
		t.Fatalf("physical default should stay selected, got %+v", kept)
	}

	onlyTunnel := selectDefaultInterfaces([]Interface{tunnel}, []Interface{tunnel})
	if len(onlyTunnel) != 1 || onlyTunnel[0].Name != "utun7" {
		t.Fatalf("tunnel-only host should keep the tunnel, got %+v", onlyTunnel)
	}
}
