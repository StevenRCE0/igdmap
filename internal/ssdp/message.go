// Package ssdp builds and parses SSDP discovery messages and locates UPnP gateways.
package ssdp

import (
	"bufio"
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

const (
	// MulticastAddr is the standard SSDP multicast group and port.
	MulticastAddr = "239.255.255.250:1900"
	// DefaultMX is the M-SEARCH MX wait hint in seconds.
	DefaultMX = 2
)

// SearchTargets are the ST values used to find an Internet Gateway Device.
var SearchTargets = []string{
	"urn:schemas-upnp-org:device:InternetGatewayDevice:1",
	"urn:schemas-upnp-org:device:InternetGatewayDevice:2",
	"urn:schemas-upnp-org:service:WANIPConnection:1",
	"urn:schemas-upnp-org:service:WANIPConnection:2",
	"urn:schemas-upnp-org:service:WANPPPConnection:1",
}

// Response is a parsed SSDP HTTP-like datagram.
type Response struct {
	StartLine string
	Headers   map[string]string
	Location  string
	ST        string
	USN       string
	Server    string
	NT        string
	NTS       string
}

// BuildMSearch returns an SSDP M-SEARCH datagram for the given search target.
func BuildMSearch(st string, mx int) []byte {
	if mx < 1 {
		mx = 1
	}
	if mx > 5 {
		mx = 5
	}
	var b strings.Builder
	b.WriteString("M-SEARCH * HTTP/1.1\r\n")
	b.WriteString("HOST: 239.255.255.250:1900\r\n")
	b.WriteString("MAN: \"ssdp:discover\"\r\n")
	b.WriteString("MX: ")
	b.WriteString(strconv.Itoa(mx))
	b.WriteString("\r\n")
	b.WriteString("ST: ")
	b.WriteString(st)
	b.WriteString("\r\n")
	b.WriteString("USER-AGENT: igdmap/1.0 UPnP/1.1 igdmap/1.0\r\n")
	b.WriteString("\r\n")
	return []byte(b.String())
}

// ParseResponse parses an SSDP response or notification datagram.
func ParseResponse(data []byte) (*Response, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return nil, fmt.Errorf("empty SSDP datagram")
	}

	reader := bufio.NewReader(bytes.NewReader(append(data, '\n')))
	start, err := reader.ReadString('\n')
	if err != nil && start == "" {
		return nil, fmt.Errorf("read SSDP start line: %w", err)
	}
	start = strings.TrimSpace(start)
	if start == "" {
		return nil, fmt.Errorf("missing SSDP start line")
	}
	upper := strings.ToUpper(start)
	if !strings.HasPrefix(upper, "HTTP/1.") && !strings.HasPrefix(upper, "NOTIFY ") && !strings.HasPrefix(upper, "M-SEARCH ") {
		return nil, fmt.Errorf("unrecognized SSDP start line %q", start)
	}

	headers := make(map[string]string)
	for {
		line, err := reader.ReadString('\n')
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			break
		}
		key, value, ok := strings.Cut(trimmed, ":")
		if !ok {
			return nil, fmt.Errorf("malformed SSDP header %q", trimmed)
		}
		headers[strings.ToLower(strings.TrimSpace(key))] = strings.TrimSpace(value)
		if err != nil {
			break
		}
	}

	resp := &Response{
		StartLine: start,
		Headers:   headers,
		Location:  header(headers, "location"),
		ST:        header(headers, "st"),
		USN:       header(headers, "usn"),
		Server:    header(headers, "server"),
		NT:        header(headers, "nt"),
		NTS:       header(headers, "nts"),
	}
	return resp, nil
}

// ParseMSearch parses an M-SEARCH request. Used by tests and mock responders.
func ParseMSearch(data []byte) (st string, mx int, err error) {
	resp, err := ParseResponse(data)
	if err != nil {
		return "", 0, err
	}
	if !strings.HasPrefix(strings.ToUpper(resp.StartLine), "M-SEARCH ") {
		return "", 0, fmt.Errorf("not an M-SEARCH request")
	}
	man := strings.Trim(header(resp.Headers, "man"), `"`)
	if !strings.EqualFold(man, "ssdp:discover") {
		return "", 0, fmt.Errorf("M-SEARCH MAN is %q, want ssdp:discover", man)
	}
	st = header(resp.Headers, "st")
	if st == "" {
		return "", 0, fmt.Errorf("M-SEARCH missing ST")
	}
	mx = DefaultMX
	if raw := header(resp.Headers, "mx"); raw != "" {
		n, convErr := strconv.Atoi(raw)
		if convErr != nil {
			return "", 0, fmt.Errorf("M-SEARCH MX %q is not an integer", raw)
		}
		mx = n
	}
	return st, mx, nil
}

// BuildResponse returns a unicast SSDP 200 OK datagram.
func BuildResponse(location, st, usn, server string) []byte {
	if server == "" {
		server = "igdmap-mock/1.0 UPnP/1.1 mock/1.0"
	}
	if usn == "" {
		usn = "uuid:igdmap-mock::" + st
	}
	var b strings.Builder
	b.WriteString("HTTP/1.1 200 OK\r\n")
	b.WriteString("CACHE-CONTROL: max-age=120\r\n")
	b.WriteString("EXT:\r\n")
	b.WriteString("LOCATION: ")
	b.WriteString(location)
	b.WriteString("\r\n")
	b.WriteString("SERVER: ")
	b.WriteString(server)
	b.WriteString("\r\n")
	b.WriteString("ST: ")
	b.WriteString(st)
	b.WriteString("\r\n")
	b.WriteString("USN: ")
	b.WriteString(usn)
	b.WriteString("\r\n")
	b.WriteString("\r\n")
	return []byte(b.String())
}

func header(headers map[string]string, key string) string {
	return headers[strings.ToLower(key)]
}

// StatusOK reports whether the start line is an HTTP 200 response.
func (r *Response) StatusOK() bool {
	return strings.Contains(r.StartLine, "200")
}

// IsDiscoverReply reports whether this datagram looks like a usable discovery reply.
func (r *Response) IsDiscoverReply() bool {
	if r == nil || r.Location == "" {
		return false
	}
	if strings.HasPrefix(strings.ToUpper(r.StartLine), "HTTP/1.") {
		return r.StatusOK()
	}
	if strings.HasPrefix(strings.ToUpper(r.StartLine), "NOTIFY ") {
		return strings.EqualFold(r.NTS, "ssdp:alive") || r.NTS == ""
	}
	return false
}
