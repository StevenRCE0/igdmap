// Package netiface resolves network interfaces for SSDP discovery.
package netiface

import (
	"fmt"
	"net"
	"strings"
)

// Interface is a local IPv4 interface used for SSDP.
type Interface struct {
	Name  string
	Index int
	IP    net.IP
	HW    net.HardwareAddr
	Flags net.Flags
}

// LocalIPv4 returns the IPv4 address of the target interface selected by spec.
// spec uses the same rules as Resolve: empty selects the default-route interface.
// When several default-route interfaces exist, the address used for outbound
// IPv4 traffic is preferred when it belongs to one of them.
func LocalIPv4(spec string) (string, error) {
	ifaces, err := Resolve(spec)
	if err != nil {
		return "", err
	}
	if len(ifaces) == 0 {
		return "", fmt.Errorf("no usable IPv4 network interface found")
	}
	chosen := ifaces[0]
	if strings.TrimSpace(spec) == "" && len(ifaces) > 1 {
		if outbound, outErr := outboundIPv4(); outErr == nil {
			for _, iface := range ifaces {
				if iface.IP.Equal(outbound) {
					chosen = iface
					break
				}
			}
		}
	}
	if chosen.IP == nil || chosen.IP.To4() == nil {
		name := chosen.Name
		if name == "" {
			name = "the target interface"
		}
		return "", fmt.Errorf("network interface %q has no IPv4 address", name)
	}
	return chosen.IP.To4().String(), nil
}

// TargetIPv4 chooses the local IPv4 address used when a mapping omits ip.
// An explicit interface spec wins. Otherwise discoveredIP is used when the
// gateway was found over SSDP. Otherwise the default-route interface is used.
func TargetIPv4(ifaceSpec, discoveredIP string) (string, error) {
	ifaceSpec = strings.TrimSpace(ifaceSpec)
	if ifaceSpec != "" {
		ip, err := LocalIPv4(ifaceSpec)
		if err != nil {
			return "", fmt.Errorf("could not determine local IPv4 address on the target interface: %w", err)
		}
		return ip, nil
	}
	discoveredIP = strings.TrimSpace(discoveredIP)
	if discoveredIP != "" {
		parsed := net.ParseIP(discoveredIP)
		if parsed == nil || parsed.To4() == nil {
			return "", fmt.Errorf("could not determine local IPv4 address on the target interface: discovered address %q is not IPv4", discoveredIP)
		}
		return parsed.To4().String(), nil
	}
	ip, err := LocalIPv4("")
	if err != nil {
		return "", fmt.Errorf("could not determine local IPv4 address on the target interface: %w", err)
	}
	return ip, nil
}

// TargetInterface chooses the interface used for SSDP, HTTP pinning, and omitted mapping IPs.
// An explicit interface spec wins. Otherwise the interface that owns discoveredIP
// is used. Otherwise the default-route interface is used.
func TargetInterface(ifaceSpec, discoveredIP string) (Interface, error) {
	ifaceSpec = strings.TrimSpace(ifaceSpec)
	if ifaceSpec != "" {
		ifaces, err := Resolve(ifaceSpec)
		if err != nil {
			return Interface{}, fmt.Errorf("could not determine local IPv4 address on the target interface: %w", err)
		}
		if len(ifaces) == 0 {
			return Interface{}, fmt.Errorf("could not determine local IPv4 address on the target interface")
		}
		return ifaces[0], nil
	}
	discoveredIP = strings.TrimSpace(discoveredIP)
	if discoveredIP != "" {
		parsed := net.ParseIP(discoveredIP)
		if parsed == nil || parsed.To4() == nil {
			return Interface{}, fmt.Errorf("could not determine local IPv4 address on the target interface: discovered address %q is not IPv4", discoveredIP)
		}
		iface, err := byIP(parsed)
		if err != nil {
			return Interface{}, fmt.Errorf("could not determine local IPv4 address on the target interface: %w", err)
		}
		return iface, nil
	}
	ifaces, err := DefaultInterfaces()
	if err != nil {
		return Interface{}, fmt.Errorf("could not determine local IPv4 address on the target interface: %w", err)
	}
	chosen := pickDefaultInterface(ifaces)
	if chosen.IP == nil || chosen.IP.To4() == nil {
		return Interface{}, fmt.Errorf("could not determine local IPv4 address on the target interface")
	}
	return chosen, nil
}

func pickDefaultInterface(ifaces []Interface) Interface {
	if len(ifaces) == 0 {
		return Interface{}
	}
	chosen := ifaces[0]
	if len(ifaces) > 1 {
		if outbound, outErr := outboundIPv4(); outErr == nil {
			for _, iface := range ifaces {
				if iface.IP.Equal(outbound) {
					return iface
				}
			}
		}
	}
	return chosen
}

// Resolve returns interfaces matching spec. An empty spec selects default-route
// interfaces. spec may be an interface name or an IPv4 address.
func Resolve(spec string) ([]Interface, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return DefaultInterfaces()
	}
	if ip := net.ParseIP(spec); ip != nil {
		iface, err := byIP(ip)
		if err != nil {
			return nil, err
		}
		return []Interface{iface}, nil
	}
	iface, err := byName(spec)
	if err != nil {
		return nil, err
	}
	return []Interface{iface}, nil
}

// DefaultInterfaces returns up, non-loopback IPv4 interfaces that own a default route.
// If every default-route interface is a tunnel, physical LAN interfaces are
// preferred so UPnP discovery still reaches the local gateway. If no default
// route can be determined, it falls back to the interface used to reach the
// public internet, then to every eligible IPv4 interface.
func DefaultInterfaces() ([]Interface, error) {
	names, _ := defaultRouteNames()
	var out []Interface
	seen := map[string]bool{}
	for _, name := range names {
		iface, err := byName(name)
		if err != nil {
			// Windows default-route tables often report the local IPv4 address.
			if ip := net.ParseIP(name); ip != nil {
				if byAddr, ipErr := byIP(ip); ipErr == nil {
					iface = byAddr
					err = nil
				}
			}
		}
		if err != nil {
			continue
		}
		key := iface.Name + "/" + iface.IP.String()
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, iface)
	}
	all, err := eligibleInterfaces()
	if err != nil {
		return nil, err
	}

	if len(out) > 0 {
		return selectDefaultInterfaces(out, all), nil
	}

	if ip, err := outboundIPv4(); err == nil {
		if iface, err := byIP(ip); err == nil {
			return selectDefaultInterfaces([]Interface{iface}, all), nil
		}
	}

	if len(all) == 0 {
		return nil, fmt.Errorf("no usable IPv4 network interface found")
	}
	return selectDefaultInterfaces(all, all), nil
}

// selectDefaultInterfaces keeps the current default-route interfaces unless
// every one of them is a tunnel. In that case it prefers physical LAN
// interfaces, because a VPN or Surge TUN often owns the default and multicast
// routes while the IGD sits on the LAN. Explicit --interface selection is
// unchanged.
func selectDefaultInterfaces(defaults, eligible []Interface) []Interface {
	if len(defaults) == 0 || !allTunnels(defaults) {
		return defaults
	}
	var lan []Interface
	for _, iface := range eligible {
		if IsTunnel(iface) {
			continue
		}
		lan = append(lan, iface)
	}
	if len(lan) == 0 {
		return defaults
	}
	return lan
}

func allTunnels(ifaces []Interface) bool {
	if len(ifaces) == 0 {
		return false
	}
	for _, iface := range ifaces {
		if !IsTunnel(iface) {
			return false
		}
	}
	return true
}

// IsTunnel reports whether iface looks like a VPN, TUN, or other point-to-point link.
func IsTunnel(iface Interface) bool {
	if iface.Flags&net.FlagPointToPoint != 0 {
		return true
	}
	name := strings.ToLower(iface.Name)
	for _, prefix := range []string{"utun", "tun", "tap", "wg", "ppp", "ipsec", "gif", "stf"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func byName(name string) (Interface, error) {
	ifi, err := net.InterfaceByName(name)
	if err != nil {
		return Interface{}, fmt.Errorf("network interface %q: %w", name, err)
	}
	return fromNetInterface(ifi)
}

func byIP(ip net.IP) (Interface, error) {
	want := ip
	if v4 := ip.To4(); v4 != nil {
		want = v4
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return Interface{}, fmt.Errorf("list network interfaces: %w", err)
	}
	for _, ifi := range ifaces {
		addrs, err := ifi.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var cand net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				cand = v.IP
			case *net.IPAddr:
				cand = v.IP
			}
			if cand == nil {
				continue
			}
			if cand.Equal(want) || (cand.To4() != nil && want.To4() != nil && cand.To4().Equal(want.To4())) {
				iface, err := fromNetInterface(&ifi)
				if err != nil {
					return Interface{}, err
				}
				if v4 := cand.To4(); v4 != nil {
					iface.IP = v4
				}
				return iface, nil
			}
		}
	}
	return Interface{}, fmt.Errorf("no network interface has address %s", ip)
}

func fromNetInterface(ifi *net.Interface) (Interface, error) {
	if ifi.Flags&net.FlagUp == 0 {
		return Interface{}, fmt.Errorf("network interface %q is down", ifi.Name)
	}
	ip, err := firstIPv4(ifi)
	if err != nil {
		return Interface{}, err
	}
	return Interface{
		Name:  ifi.Name,
		Index: ifi.Index,
		IP:    ip,
		HW:    ifi.HardwareAddr,
		Flags: ifi.Flags,
	}, nil
}

func firstIPv4(ifi *net.Interface) (net.IP, error) {
	addrs, err := ifi.Addrs()
	if err != nil {
		return nil, fmt.Errorf("list addresses on %s: %w", ifi.Name, err)
	}
	var linkLocal net.IP
	for _, addr := range addrs {
		var ip net.IP
		switch v := addr.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		v4 := ip.To4()
		if v4 == nil {
			continue
		}
		if v4.IsLinkLocalUnicast() {
			if linkLocal == nil {
				linkLocal = append(net.IP(nil), v4...)
			}
			continue
		}
		return append(net.IP(nil), v4...), nil
	}
	if linkLocal != nil {
		return linkLocal, nil
	}
	return nil, fmt.Errorf("network interface %q has no IPv4 address", ifi.Name)
}

func eligibleInterfaces() ([]Interface, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("list network interfaces: %w", err)
	}
	var out []Interface
	for _, ifi := range ifaces {
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagLoopback != 0 {
			continue
		}
		iface, err := fromNetInterface(&ifi)
		if err != nil {
			continue
		}
		out = append(out, iface)
	}
	return out, nil
}

func outboundIPv4() (net.IP, error) {
	conn, err := net.Dial("udp", "1.1.1.1:80")
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	addr, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || addr.IP == nil {
		return nil, fmt.Errorf("could not determine outbound IPv4 address")
	}
	v4 := addr.IP.To4()
	if v4 == nil {
		return nil, fmt.Errorf("outbound address %s is not IPv4", addr.IP)
	}
	return v4, nil
}

// NetInterface returns the stdlib interface value for multicast socket options.
func (i Interface) NetInterface() (*net.Interface, error) {
	return net.InterfaceByIndex(i.Index)
}
