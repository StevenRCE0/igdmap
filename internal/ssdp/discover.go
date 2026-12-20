package ssdp

import (
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"igdmap/internal/netiface"
)

// Found is one SSDP responder that advertised a LOCATION URL.
type Found struct {
	Location  string
	ST        string
	USN       string
	Server    string
	Interface string
	LocalIP   string
}

// Options controls SSDP discovery.
type Options struct {
	Interfaces []netiface.Interface
	Timeout    time.Duration
	SearchAddr string
	Verbose    io.Writer
}

// Discover sends M-SEARCH on each interface and returns unique LOCATION URLs.
func Discover(ctx context.Context, opts Options) ([]Found, error) {
	if opts.Timeout <= 0 {
		opts.Timeout = 3 * time.Second
	}
	if opts.SearchAddr == "" {
		opts.SearchAddr = MulticastAddr
	}
	if len(opts.Interfaces) == 0 {
		return nil, fmt.Errorf("no network interfaces available for SSDP discovery")
	}

	mx := int(opts.Timeout.Seconds())
	if mx < 1 {
		mx = 1
	}
	if mx > 5 {
		mx = 5
	}

	seen := map[string]Found{}
	var firstErr error
	for _, iface := range opts.Interfaces {
		found, err := discoverOnInterface(ctx, iface, opts, mx)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		for _, item := range found {
			if _, ok := seen[item.Location]; !ok {
				seen[item.Location] = item
			}
		}
	}

	out := make([]Found, 0, len(seen))
	for _, item := range seen {
		out = append(out, item)
	}
	if len(out) == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, fmt.Errorf("SSDP discovery timed out with no replies")
	}
	return out, nil
}

func discoverOnInterface(ctx context.Context, iface netiface.Interface, opts Options, mx int) ([]Found, error) {
	laddr := &net.UDPAddr{IP: iface.IP, Port: 0}
	conn, err := net.ListenUDP("udp4", laddr)
	if err != nil {
		return nil, fmt.Errorf("bind SSDP socket on %s (%s): %w", iface.Name, iface.IP, err)
	}
	defer conn.Close()

	pin, err := netiface.PinUDP(conn, iface)
	if err != nil {
		return nil, fmt.Errorf("pin SSDP socket to %s (%s): %w", iface.Name, iface.IP, err)
	}
	iface = pin.Interface

	dst, err := net.ResolveUDPAddr("udp4", opts.SearchAddr)
	if err != nil {
		return nil, fmt.Errorf("resolve SSDP address %s: %w", opts.SearchAddr, err)
	}

	if opts.Verbose != nil {
		fmt.Fprintf(opts.Verbose, "ssdp: searching on %s (%s) via %s\n", iface.Name, iface.IP, opts.SearchAddr)
		fmt.Fprintf(opts.Verbose, "ssdp: pinned to interface %s index %d\n", iface.Name, iface.Index)
		if pin.Warning != "" {
			fmt.Fprintf(opts.Verbose, "ssdp: %s\n", pin.Warning)
		}
	}

	for _, st := range SearchTargets {
		msg := BuildMSearch(st, mx)
		if _, err := conn.WriteToUDP(msg, dst); err != nil {
			return nil, fmt.Errorf("send M-SEARCH on %s: %w", iface.Name, err)
		}
	}

	deadline := time.Now().Add(opts.Timeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	_ = conn.SetReadDeadline(deadline)

	var found []Found
	seen := map[string]bool{}
	buf := make([]byte, 65535)
	for {
		if err := ctx.Err(); err != nil {
			break
		}
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				break
			}
			if opts.Verbose != nil {
				fmt.Fprintf(opts.Verbose, "ssdp: read on %s: %v\n", iface.Name, err)
			}
			break
		}
		resp, err := ParseResponse(buf[:n])
		if err != nil {
			continue
		}
		if !resp.IsDiscoverReply() {
			continue
		}
		if opts.Verbose != nil {
			fmt.Fprintf(opts.Verbose, "ssdp: reply from %s ST=%s LOCATION=%s\n", iface.Name, resp.ST, resp.Location)
		}
		if seen[resp.Location] {
			continue
		}
		seen[resp.Location] = true
		found = append(found, Found{
			Location:  resp.Location,
			ST:        firstNonEmpty(resp.ST, resp.NT),
			USN:       resp.USN,
			Server:    resp.Server,
			Interface: iface.Name,
			LocalIP:   iface.IP.String(),
		})
	}
	return found, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
