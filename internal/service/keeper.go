package service

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"igdmap/internal/config"
	"igdmap/internal/igd"
	"igdmap/internal/netiface"
	"igdmap/internal/ssdp"
)

// Keeper keeps config mappings applied on the local UPnP gateway.
type Keeper struct {
	ConfigPath string
	Interface  string
	Location   string
	SearchAddr string
	Refresh    time.Duration
	Timeout    time.Duration
	Log        io.Writer
	// LookupLocalIP, when set, overrides interface address lookup.
	LookupLocalIP func() (string, error)
}

// Run applies mappings until ctx is cancelled, then removes them.
func (k *Keeper) Run(ctx context.Context) error {
	if k.Refresh <= 0 {
		k.Refresh = DefaultRefresh
	}
	if k.Timeout <= 0 {
		k.Timeout = 3 * time.Second
	}
	if k.Log == nil {
		k.Log = io.Discard
	}

	k.logf("starting mapping keeper config=%s", k.ConfigPath)
	if err := k.apply(ctx); err != nil {
		k.logf("initial apply failed: %v", err)
	}

	refresh := time.NewTicker(k.Refresh)
	defer refresh.Stop()
	watch := time.NewTicker(5 * time.Second)
	defer watch.Stop()

	fingerprint := k.networkFingerprint()
	for {
		select {
		case <-ctx.Done():
			k.logf("stopping; removing mappings")
			stopCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			err := k.remove(stopCtx)
			cancel()
			if err != nil {
				k.logf("cleanup failed: %v", err)
			}
			return nil
		case <-refresh.C:
			if err := k.apply(ctx); err != nil {
				k.logf("re-apply failed: %v", err)
			}
		case <-watch.C:
			next := k.networkFingerprint()
			if next != fingerprint {
				k.logf("network change detected (%s -> %s); re-applying mappings", fingerprint, next)
				fingerprint = next
				if err := k.apply(ctx); err != nil {
					k.logf("re-apply after network change failed: %v", err)
				}
			}
		}
	}
}

// ApplyOnce loads the config and adds every mapping.
func (k *Keeper) ApplyOnce(ctx context.Context) error {
	return k.apply(ctx)
}

// RemoveOnce deletes every mapping listed in the config.
func (k *Keeper) RemoveOnce(ctx context.Context) error {
	return k.remove(ctx)
}

func (k *Keeper) apply(ctx context.Context) error {
	mappings, client, err := k.connect(ctx)
	if err != nil {
		return err
	}
	mappings, err = k.resolveMappingIPs(mappings, client)
	if err != nil {
		return err
	}
	var firstErr error
	for _, m := range mappings {
		req := igd.PortMapping{
			InternalIP:   m.InternalIP,
			InternalPort: m.InternalPort,
			ExternalPort: m.ExternalPort,
			Protocol:     m.Protocol,
			Description:  m.Description,
			Lease:        m.Lease,
		}
		var addErr error
		if m.AutoIP {
			addErr = client.ReplacePortMapping(ctx, req)
		} else {
			addErr = client.AddPortMapping(ctx, req)
		}
		if addErr != nil {
			k.logf("add %s %s:%d failed: %v", m.Protocol, m.InternalIP, m.InternalPort, addErr)
			if firstErr == nil {
				firstErr = addErr
			}
			continue
		}
		k.logf("applied %s %s:%d -> external %d lease=%d", m.Protocol, m.InternalIP, m.InternalPort, m.ExternalPort, m.Lease)
	}
	return firstErr
}

func (k *Keeper) resolveMappingIPs(mappings []config.Mapping, client *igd.Client) ([]config.Mapping, error) {
	if !config.NeedsLocalIP(mappings) {
		return mappings, nil
	}
	localIP, err := k.localIPv4(client)
	if err != nil {
		return nil, err
	}
	resolved, err := config.ApplyLocalIP(mappings, localIP)
	if err != nil {
		return nil, err
	}
	k.logf("using local IP %s for mappings that omit ip", localIP)
	return resolved, nil
}

func (k *Keeper) localIPv4(client *igd.Client) (string, error) {
	if k.LookupLocalIP != nil {
		ip, err := k.LookupLocalIP()
		if err != nil {
			return "", fmt.Errorf("could not determine local IPv4 address on the target interface: %w", err)
		}
		return ip, nil
	}
	discovered := ""
	if client != nil && client.Gateway != nil {
		discovered = client.Gateway.LocalIP
	}
	return netiface.TargetIPv4(k.Interface, discovered)
}

func (k *Keeper) remove(ctx context.Context) error {
	mappings, client, err := k.connect(ctx)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	var firstErr error
	for _, m := range mappings {
		key := fmt.Sprintf("%s/%d", m.Protocol, m.ExternalPort)
		if seen[key] {
			continue
		}
		seen[key] = true
		if err := client.DeletePortMapping(ctx, m.ExternalPort, m.Protocol); err != nil {
			k.logf("remove %s external %d failed: %v", m.Protocol, m.ExternalPort, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		k.logf("removed %s external %d", m.Protocol, m.ExternalPort)
	}
	return firstErr
}

func (k *Keeper) connect(ctx context.Context) ([]config.Mapping, *igd.Client, error) {
	mappings, err := config.Load(k.ConfigPath)
	if err != nil {
		return nil, nil, err
	}
	var gw *igd.Gateway
	var httpClient *http.Client
	if k.Location != "" {
		var localIP string
		httpClient, localIP, err = k.boundHTTPClient("")
		if err != nil {
			return nil, nil, err
		}
		gw, err = igd.FetchGateway(ctx, k.Location, httpClient)
		if err != nil {
			return nil, nil, err
		}
		gw.LocalIP = localIP
		if iface, ifaceErr := netiface.TargetInterface(k.Interface, localIP); ifaceErr == nil {
			gw.Interface = iface.Name
		}
	} else {
		gw, httpClient, err = k.discover(ctx)
		if err != nil {
			return nil, nil, err
		}
	}
	return mappings, igd.NewClient(gw, httpClient), nil
}

func (k *Keeper) boundHTTPClient(discoveredIP string) (*http.Client, string, error) {
	iface, err := netiface.TargetInterface(k.Interface, discoveredIP)
	if err != nil {
		return nil, "", err
	}
	localIP := iface.IP.To4().String()
	client, warning, err := igd.NewPinnedHTTPClient(10*time.Second, localIP, iface)
	if err != nil {
		return nil, "", err
	}
	k.logf("HTTP pinned to interface %s index %d (%s)", iface.Name, iface.Index, localIP)
	if warning != "" {
		k.logf("%s", warning)
	}
	return client, localIP, nil
}

func (k *Keeper) discover(ctx context.Context) (*igd.Gateway, *http.Client, error) {
	ifaces, err := netiface.Resolve(k.Interface)
	if err != nil {
		return nil, nil, err
	}
	timeout := k.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	discoverCtx, cancel := context.WithTimeout(ctx, timeout+time.Second)
	defer cancel()
	found, err := ssdp.Discover(discoverCtx, ssdp.Options{
		Interfaces: ifaces,
		Timeout:    timeout,
		SearchAddr: k.SearchAddr,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", igd.ErrNoGateway, err)
	}
	var lastErr error
	for _, item := range found {
		httpClient, localIP, bindErr := k.boundHTTPClient(item.LocalIP)
		if bindErr != nil {
			return nil, nil, bindErr
		}
		gw, fetchErr := igd.FetchGateway(ctx, item.Location, httpClient)
		if fetchErr != nil {
			lastErr = fetchErr
			continue
		}
		gw.Interface = item.Interface
		gw.LocalIP = localIP
		return gw, httpClient, nil
	}
	if lastErr != nil {
		return nil, nil, lastErr
	}
	return nil, nil, igd.ErrNoGateway
}

func (k *Keeper) networkFingerprint() string {
	ifaces, err := netiface.Resolve(k.Interface)
	if err != nil {
		return "unavailable:" + err.Error()
	}
	parts := make([]string, 0, len(ifaces))
	for _, iface := range ifaces {
		parts = append(parts, iface.Name+"="+iface.IP.String())
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func (k *Keeper) logf(format string, args ...any) {
	if k.Log == nil {
		return
	}
	fmt.Fprintf(k.Log, "igdmap: "+format+"\n", args...)
}

// RefreshForMappings shortens the default refresh interval when finite leases are used.
func RefreshForMappings(mappings []config.Mapping, requested time.Duration) time.Duration {
	refresh := requested
	if refresh <= 0 {
		refresh = DefaultRefresh
	}
	for _, m := range mappings {
		if m.Lease <= 0 {
			continue
		}
		half := time.Duration(m.Lease) * time.Second / 2
		if half < MinRefresh {
			half = MinRefresh
		}
		if half < refresh {
			refresh = half
		}
	}
	if refresh < MinRefresh {
		refresh = MinRefresh
	}
	return refresh
}
