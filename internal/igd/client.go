package igd

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"igdmap/internal/netiface"
)

const maxListEntries = 4096

// Client talks to one IGD control URL.
type Client struct {
	Gateway    *Gateway
	HTTPClient *http.Client
	UserAgent  string
}

// NewHTTPClient returns an HTTP client suitable for LAN IGD devices.
// HTTPS locations on private addresses skip certificate verification because
// consumer routers commonly present self-signed certificates.
// Environment proxies are not used: router requests stay on the local LAN.
func NewHTTPClient(timeout time.Duration) *http.Client {
	client, _ := newHTTPClient(timeout, nil, netiface.Interface{})
	return client
}

// NewBoundHTTPClient returns an HTTP client whose connections originate from localIP.
// Binding is checked immediately so a missing address fails instead of falling
// back to another interface.
func NewBoundHTTPClient(timeout time.Duration, localIP string) (*http.Client, error) {
	client, _, err := NewPinnedHTTPClient(timeout, localIP, netiface.Interface{})
	return client, err
}

// NewPinnedHTTPClient binds HTTP connections to localIP and pins them to iface
// when an interface is provided. The returned warning is non-empty when a
// best-effort device bind could not be applied.
func NewPinnedHTTPClient(timeout time.Duration, localIP string, iface netiface.Interface) (*http.Client, string, error) {
	parsed := net.ParseIP(strings.TrimSpace(localIP))
	if parsed == nil || parsed.To4() == nil {
		return nil, "", fmt.Errorf("could not bind HTTP connection to local address %q: not a valid IPv4 address", localIP)
	}
	client, err := newHTTPClient(timeout, parsed.To4(), iface)
	if err != nil {
		return nil, "", err
	}
	warning := ""
	if iface.Name != "" || iface.Index > 0 || iface.IP != nil {
		pin, pinErr := netiface.ProbePin(iface)
		if pinErr != nil {
			return nil, "", pinErr
		}
		warning = pin.Warning
	}
	return client, warning, nil
}

func newHTTPClient(timeout time.Duration, localIP net.IP, iface netiface.Interface) (*http.Client, error) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	dialer := &net.Dialer{
		Timeout:   timeout,
		KeepAlive: 30 * time.Second,
	}
	pinIface := iface.Name != "" || iface.Index > 0
	if localIP != nil {
		dialer.LocalAddr = &net.TCPAddr{IP: localIP, Port: 0}
		ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: localIP, Port: 0})
		if err != nil {
			return nil, fmt.Errorf("could not bind HTTP connection to local address %s: %w", localIP, err)
		}
		_ = ln.Close()
	}
	if pinIface {
		dialer.Control = func(network, address string, c syscall.RawConn) error {
			_, err := netiface.PinTCP(c, iface)
			return err
		}
	}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := dialer.DialContext(ctx, network, addr)
			if err != nil && localIP != nil && isLocalBindError(err) {
				return nil, fmt.Errorf("could not bind HTTP connection to local address %s: %w", localIP, err)
			}
			return conn, err
		},
		TLSHandshakeTimeout: timeout,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true, // LAN IGD devices; see comment above
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("too many redirects")
			}
			return nil
		},
	}, nil
}

func isLocalBindError(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "bind") ||
		strings.Contains(msg, "cannot assign requested address") ||
		strings.Contains(msg, "can't assign requested address")
}

// FetchGateway downloads and parses the device description at location.
func FetchGateway(ctx context.Context, location string, httpClient *http.Client) (*Gateway, error) {
	if httpClient == nil {
		httpClient = NewHTTPClient(10 * time.Second)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return nil, fmt.Errorf("fetch device description: %w", err)
	}
	req.Header.Set("User-Agent", "igdmap/1.0")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: could not fetch device description at %s: %v", ErrUPnPDisabled, location, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read device description: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: device description at %s returned HTTP %d", ErrUPnPDisabled, location, resp.StatusCode)
	}
	gw, err := ParseDeviceDescription(location, body)
	if err != nil {
		return nil, err
	}
	return gw, nil
}

// NewClient binds a gateway to an HTTP client.
func NewClient(gw *Gateway, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = NewHTTPClient(10 * time.Second)
	}
	return &Client{Gateway: gw, HTTPClient: httpClient, UserAgent: "igdmap/1.0"}
}

// ExternalIP returns the gateway WAN address.
func (c *Client) ExternalIP(ctx context.Context) (string, error) {
	body, err := c.soap(ctx, "GetExternalIPAddress", nil)
	if err != nil {
		return "", err
	}
	return ParseExternalIP(body)
}

// AddPortMapping creates or replaces a mapping. Permanent lease is retried if the
// gateway rejects a non-zero duration. A conflict is treated as success when the
// existing entry already points at the same internal client and port.
func (c *Client) AddPortMapping(ctx context.Context, m PortMapping) error {
	err := c.addOnce(ctx, m)
	if err == nil {
		return nil
	}
	if IsFaultCode(err, ErrCodeOnlyPermanentLeases) && m.Lease != 0 {
		m.Lease = 0
		err = c.addOnce(ctx, m)
		if err == nil {
			return nil
		}
	}
	if IsFaultCode(err, ErrCodeConflictInMappingEntry) {
		existing, getErr := c.GetSpecificPortMapping(ctx, m.ExternalPort, m.Protocol)
		if getErr == nil && existing != nil &&
			existing.InternalClient == m.InternalIP &&
			existing.InternalPort == m.InternalPort {
			return nil
		}
	}
	return err
}

// ReplacePortMapping adds a mapping, and if the gateway reports a conflict with a
// different internal client, deletes the existing entry and adds the new one.
// This is used when the internal IP was chosen automatically and may have changed.
func (c *Client) ReplacePortMapping(ctx context.Context, m PortMapping) error {
	err := c.AddPortMapping(ctx, m)
	if err == nil {
		return nil
	}
	if !IsFaultCode(err, ErrCodeConflictInMappingEntry) {
		return err
	}
	if delErr := c.DeletePortMapping(ctx, m.ExternalPort, m.Protocol); delErr != nil {
		return err
	}
	return c.AddPortMapping(ctx, m)
}

func (c *Client) addOnce(ctx context.Context, m PortMapping) error {
	args := [][2]string{
		{"NewRemoteHost", ""},
		{"NewExternalPort", strconv.Itoa(m.ExternalPort)},
		{"NewProtocol", m.Protocol},
		{"NewInternalPort", strconv.Itoa(m.InternalPort)},
		{"NewInternalClient", m.InternalIP},
		{"NewEnabled", "1"},
		{"NewPortMappingDescription", m.Description},
		{"NewLeaseDuration", strconv.Itoa(m.Lease)},
	}
	_, err := c.soap(ctx, "AddPortMapping", args)
	return err
}

// DeletePortMapping removes a mapping by external port and protocol.
// A missing entry is treated as success so remove is idempotent.
func (c *Client) DeletePortMapping(ctx context.Context, externalPort int, protocol string) error {
	args := [][2]string{
		{"NewRemoteHost", ""},
		{"NewExternalPort", strconv.Itoa(externalPort)},
		{"NewProtocol", protocol},
	}
	_, err := c.soap(ctx, "DeletePortMapping", args)
	if IsFaultCode(err, ErrCodeNoSuchEntryInArray) {
		return nil
	}
	return err
}

// GetSpecificPortMapping looks up one mapping.
func (c *Client) GetSpecificPortMapping(ctx context.Context, externalPort int, protocol string) (*PortMappingEntry, error) {
	args := [][2]string{
		{"NewRemoteHost", ""},
		{"NewExternalPort", strconv.Itoa(externalPort)},
		{"NewProtocol", protocol},
	}
	body, err := c.soap(ctx, "GetSpecificPortMappingEntry", args)
	if err != nil {
		return nil, err
	}
	return ParsePortMappingEntry("GetSpecificPortMappingEntry", body)
}

// ListPortMappings walks GetGenericPortMappingEntry until the gateway reports the end.
func (c *Client) ListPortMappings(ctx context.Context) ([]PortMappingEntry, error) {
	var out []PortMappingEntry
	for i := 0; i < maxListEntries; i++ {
		args := [][2]string{{"NewPortMappingIndex", strconv.Itoa(i)}}
		body, err := c.soap(ctx, "GetGenericPortMappingEntry", args)
		if err != nil {
			if IsFaultCode(err, ErrCodeSpecifiedArrayIndexInvalid) || IsFaultCode(err, ErrCodeNoSuchEntryInArray) {
				return out, nil
			}
			// Some gateways return HTTP 500 with an empty body at the end of the table.
			var fault *Fault
			if errors.As(err, &fault) && fault.Code == 0 && i > 0 {
				return out, nil
			}
			if i == 0 {
				return nil, err
			}
			return out, nil
		}
		entry, err := ParsePortMappingEntry("GetGenericPortMappingEntry", body)
		if err != nil {
			if i == 0 {
				return nil, err
			}
			return out, nil
		}
		if entry.ExternalPort == 0 && entry.InternalClient == "" {
			return out, nil
		}
		out = append(out, *entry)
	}
	return out, fmt.Errorf("listing port mappings stopped after %d entries", maxListEntries)
}

// PortMapping is a mapping to add.
type PortMapping struct {
	InternalIP   string
	InternalPort int
	ExternalPort int
	Protocol     string
	Description  string
	Lease        int
}

func (c *Client) soap(ctx context.Context, action string, args [][2]string) ([]byte, error) {
	if c.Gateway == nil {
		return nil, fmt.Errorf("no gateway configured")
	}
	payload := BuildSOAPRequest(c.Gateway.ServiceType, action, args)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Gateway.ControlURL, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", action, err)
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", SOAPActionHeader(c.Gateway.ServiceType, action))
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Connection", "close")
	if u, err := url.Parse(c.Gateway.ControlURL); err == nil {
		req.Host = u.Host
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %s request to %s failed: %v", ErrUPnPDisabled, action, c.Gateway.ControlURL, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%s: read response: %w", action, err)
	}
	if fault := ParseSOAPFault(action, resp.StatusCode, body); fault != nil {
		if fault.Code == ErrCodeActionNotAuthorized {
			return nil, fmt.Errorf("%w: %s", ErrUPnPDisabled, fault.Error())
		}
		return nil, fault
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &Fault{Action: action, HTTPStatus: resp.StatusCode, Description: strings.TrimSpace(string(body)), Body: string(body)}
	}
	return body, nil
}
