// Package config loads and validates igdmap TOML configuration files.
package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// MaxRangeSize is the largest inclusive port range a single mapping may expand to.
const MaxRangeSize = 1024

const (
	defaultProtocol    = "TCP"
	defaultDescription = "igdmap"
	defaultLease       = 0
)

// File is the on-disk TOML document.
type File struct {
	IP          string       `toml:"ip"`
	Protocol    string       `toml:"protocol"`
	Description string       `toml:"description"`
	Lease       *int64       `toml:"lease"`
	Mapping     []RawMapping `toml:"mapping"`
}

// RawMapping is one [[mapping]] table before validation and range expansion.
type RawMapping struct {
	IP           string `toml:"ip"`
	Port         *int64 `toml:"port"`
	Ports        string `toml:"ports"`
	Protocol     string `toml:"protocol"`
	ExternalPort *int64 `toml:"external_port"`
	Description  string `toml:"description"`
	Lease        *int64 `toml:"lease"`
}

// Mapping is one concrete port-forward rule after range expansion.
type Mapping struct {
	InternalIP   string
	InternalPort int
	ExternalPort int
	Protocol     string
	Description  string
	Lease        int
	// AutoIP is true when ip was omitted and no file-level default was set.
	// Callers fill InternalIP from the local interface before talking to the gateway.
	AutoIP bool
}

// Load reads path and returns expanded, validated mappings.
func Load(path string) ([]Mapping, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	mappings, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	return mappings, nil
}

// Parse decodes TOML bytes and returns expanded, validated mappings.
func Parse(data []byte) ([]Mapping, error) {
	var file File
	if err := toml.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("parse TOML: %w", err)
	}
	return Expand(file)
}

// Expand validates file-level defaults and expands each mapping, including ranges.
func Expand(file File) ([]Mapping, error) {
	if len(file.Mapping) == 0 {
		return nil, fmt.Errorf("no [[mapping]] entries found")
	}

	fileProtocol := strings.TrimSpace(file.Protocol)
	if fileProtocol != "" {
		normalized, err := normalizeProtocol(fileProtocol)
		if err != nil {
			return nil, fmt.Errorf("file protocol: %w", err)
		}
		fileProtocol = normalized
	}

	fileLease := int64(defaultLease)
	if file.Lease != nil {
		if err := validateLease(*file.Lease); err != nil {
			return nil, fmt.Errorf("file lease: %w", err)
		}
		fileLease = *file.Lease
	}

	fileDescription := strings.TrimSpace(file.Description)

	fileIP := strings.TrimSpace(file.IP)
	if fileIP != "" {
		normalized, err := normalizeIPv4(fileIP)
		if err != nil {
			return nil, fmt.Errorf("file ip: %w", err)
		}
		fileIP = normalized
	}

	var out []Mapping
	for i, raw := range file.Mapping {
		expanded, err := expandOne(i+1, raw, fileIP, fileProtocol, fileDescription, fileLease)
		if err != nil {
			return nil, err
		}
		out = append(out, expanded...)
	}
	return out, nil
}

func expandOne(index int, raw RawMapping, fileIP, fileProtocol, fileDescription string, fileLease int64) ([]Mapping, error) {
	prefix := fmt.Sprintf("mapping %d", index)

	ip := strings.TrimSpace(raw.IP)
	if ip == "" {
		ip = fileIP
	}
	autoIP := ip == ""
	if !autoIP {
		normalized, err := normalizeIPv4(ip)
		if err != nil {
			return nil, fmt.Errorf("%s: ip %q is not a valid IPv4 address", prefix, raw.IP)
		}
		ip = normalized
	}

	start, end, err := parsePorts(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", prefix, err)
	}

	protocol := strings.TrimSpace(raw.Protocol)
	if protocol == "" {
		protocol = fileProtocol
	}
	if protocol == "" {
		protocol = defaultProtocol
	}
	protocol, err = normalizeProtocol(protocol)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", prefix, err)
	}

	extStart := start
	if raw.ExternalPort != nil {
		if err := validatePort(*raw.ExternalPort); err != nil {
			return nil, fmt.Errorf("%s: external_port: %w", prefix, err)
		}
		extStart = int(*raw.ExternalPort)
	}
	span := end - start
	extEnd := extStart + span
	if extEnd > 65535 {
		return nil, fmt.Errorf("%s: external port range %d-%d exceeds 65535", prefix, extStart, extEnd)
	}

	lease := fileLease
	if raw.Lease != nil {
		if err := validateLease(*raw.Lease); err != nil {
			return nil, fmt.Errorf("%s: lease: %w", prefix, err)
		}
		lease = *raw.Lease
	}

	description := strings.TrimSpace(raw.Description)
	if description == "" {
		description = fileDescription
	}
	if description == "" {
		description = defaultDescription
	}

	out := make([]Mapping, 0, span+1)
	for offset := 0; offset <= span; offset++ {
		internal := start + offset
		external := extStart + offset
		desc := description
		if span > 0 && description == defaultDescription {
			desc = fmt.Sprintf("%s-%d", defaultDescription, internal)
		}
		out = append(out, Mapping{
			InternalIP:   ip,
			InternalPort: internal,
			ExternalPort: external,
			Protocol:     protocol,
			Description:  desc,
			Lease:        int(lease),
			AutoIP:       autoIP,
		})
	}
	return out, nil
}

func parsePorts(raw RawMapping) (start, end int, err error) {
	hasPort := raw.Port != nil
	hasPorts := strings.TrimSpace(raw.Ports) != ""
	if hasPort && hasPorts {
		return 0, 0, fmt.Errorf("specify either port or ports, not both")
	}
	if !hasPort && !hasPorts {
		return 0, 0, fmt.Errorf("port or ports is required")
	}
	if hasPort {
		if err := validatePort(*raw.Port); err != nil {
			return 0, 0, fmt.Errorf("port: %w", err)
		}
		p := int(*raw.Port)
		return p, p, nil
	}
	return parsePortSpec(strings.TrimSpace(raw.Ports))
}

func parsePortSpec(spec string) (start, end int, err error) {
	if spec == "" {
		return 0, 0, fmt.Errorf("ports is empty")
	}
	if strings.Contains(spec, "-") {
		parts := strings.Split(spec, "-")
		if len(parts) != 2 {
			return 0, 0, fmt.Errorf("ports %q is not a valid range (want START-END)", spec)
		}
		start64, err := parsePortNumber(strings.TrimSpace(parts[0]))
		if err != nil {
			return 0, 0, fmt.Errorf("ports start: %w", err)
		}
		end64, err := parsePortNumber(strings.TrimSpace(parts[1]))
		if err != nil {
			return 0, 0, fmt.Errorf("ports end: %w", err)
		}
		if start64 > end64 {
			return 0, 0, fmt.Errorf("ports range %d-%d is reversed", start64, end64)
		}
		size := end64 - start64 + 1
		if size > MaxRangeSize {
			return 0, 0, fmt.Errorf("ports range %d-%d has %d ports; maximum is %d", start64, end64, size, MaxRangeSize)
		}
		return int(start64), int(end64), nil
	}
	p, err := parsePortNumber(spec)
	if err != nil {
		return 0, 0, fmt.Errorf("ports: %w", err)
	}
	return int(p), int(p), nil
}

func parsePortNumber(s string) (int64, error) {
	if s == "" {
		return 0, fmt.Errorf("port number is empty")
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a port number", s)
	}
	if err := validatePort(n); err != nil {
		return 0, err
	}
	return n, nil
}

func validatePort(n int64) error {
	if n < 1 || n > 65535 {
		return fmt.Errorf("%d is outside 1-65535", n)
	}
	return nil
}

func validateLease(n int64) error {
	if n < 0 {
		return fmt.Errorf("%d is negative", n)
	}
	if n > 4294967295 {
		return fmt.Errorf("%d exceeds 4294967295 seconds", n)
	}
	return nil
}

func normalizeIPv4(ip string) (string, error) {
	parsedIP := net.ParseIP(strings.TrimSpace(ip))
	if parsedIP == nil || parsedIP.To4() == nil {
		return "", fmt.Errorf("%q is not a valid IPv4 address", ip)
	}
	return parsedIP.To4().String(), nil
}

// NeedsLocalIP reports whether any mapping omitted ip and needs the local address.
func NeedsLocalIP(mappings []Mapping) bool {
	for _, m := range mappings {
		if m.AutoIP {
			return true
		}
	}
	return false
}

// ApplyLocalIP fills omitted mapping IPs with localIP. Explicit addresses are left unchanged.
func ApplyLocalIP(mappings []Mapping, localIP string) ([]Mapping, error) {
	out := make([]Mapping, len(mappings))
	copy(out, mappings)
	if !NeedsLocalIP(out) {
		return out, nil
	}
	normalized, err := normalizeIPv4(localIP)
	if err != nil {
		return nil, fmt.Errorf("could not determine local IPv4 address on the target interface")
	}
	for i := range out {
		if out[i].AutoIP {
			out[i].InternalIP = normalized
		}
	}
	return out, nil
}

func normalizeProtocol(p string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(p)) {
	case "TCP":
		return "TCP", nil
	case "UDP":
		return "UDP", nil
	default:
		return "", fmt.Errorf("protocol %q must be TCP or UDP", p)
	}
}
