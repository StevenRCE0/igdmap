package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseSingleMappingDefaults(t *testing.T) {
	mappings, err := Parse([]byte(`
[[mapping]]
ip = "192.168.1.10"
port = 8080
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(mappings) != 1 {
		t.Fatalf("got %d mappings", len(mappings))
	}
	m := mappings[0]
	if m.InternalIP != "192.168.1.10" || m.InternalPort != 8080 || m.ExternalPort != 8080 {
		t.Fatalf("unexpected mapping: %+v", m)
	}
	if m.Protocol != "TCP" || m.Description != "igdmap" || m.Lease != 0 {
		t.Fatalf("defaults not applied: %+v", m)
	}
}

func TestParseFileDefaultsAndOverrides(t *testing.T) {
	mappings, err := Parse([]byte(`
protocol = "udp"
lease = 60
description = "shared"

[[mapping]]
ip = "10.0.0.5"
port = 53

[[mapping]]
ip = "10.0.0.6"
port = 5353
protocol = "TCP"
lease = 0
description = "mdns"
`))
	if err != nil {
		t.Fatal(err)
	}
	if mappings[0].Protocol != "UDP" || mappings[0].Lease != 60 || mappings[0].Description != "shared" {
		t.Fatalf("file defaults: %+v", mappings[0])
	}
	if mappings[1].Protocol != "TCP" || mappings[1].Lease != 0 || mappings[1].Description != "mdns" {
		t.Fatalf("overrides: %+v", mappings[1])
	}
}

func TestParsePortRangeAndExternalStart(t *testing.T) {
	mappings, err := Parse([]byte(`
[[mapping]]
ip = "192.168.0.8"
ports = "5000-5002"
external_port = 15000
protocol = "tcp"
description = "media"
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(mappings) != 3 {
		t.Fatalf("got %d mappings", len(mappings))
	}
	for i, m := range mappings {
		if m.InternalPort != 5000+i || m.ExternalPort != 15000+i {
			t.Fatalf("range entry %d: %+v", i, m)
		}
		if m.Protocol != "TCP" || m.Description != "media" {
			t.Fatalf("range metadata %d: %+v", i, m)
		}
	}
}

func TestParsePortsSingleValue(t *testing.T) {
	mappings, err := Parse([]byte(`
[[mapping]]
ip = "192.168.1.2"
ports = "443"
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(mappings) != 1 || mappings[0].InternalPort != 443 {
		t.Fatalf("got %+v", mappings)
	}
}

func TestParseRejectsInvalidConfigs(t *testing.T) {
	cases := []struct {
		name string
		toml string
		want string
	}{
		{"empty", ``, "no [[mapping]]"},
		{"bad ip", "[[mapping]]\nip = \"not-an-ip\"\nport = 80\n", "IPv4"},
		{"bad file ip", "ip = \"not-an-ip\"\n[[mapping]]\nport = 80\n", "IPv4"},
		{"ipv6", "[[mapping]]\nip = \"::1\"\nport = 80\n", "IPv4"},
		{"missing port", "[[mapping]]\nip = \"192.168.1.1\"\n", "port or ports"},
		{"both port fields", "[[mapping]]\nip = \"192.168.1.1\"\nport = 80\nports = \"81\"\n", "either port or ports"},
		{"port zero", "[[mapping]]\nip = \"192.168.1.1\"\nport = 0\n", "1-65535"},
		{"port high", "[[mapping]]\nip = \"192.168.1.1\"\nport = 65536\n", "1-65535"},
		{"bad protocol", "[[mapping]]\nip = \"192.168.1.1\"\nport = 80\nprotocol = \"ICMP\"\n", "TCP or UDP"},
		{"reversed range", "[[mapping]]\nip = \"192.168.1.1\"\nports = \"90-80\"\n", "reversed"},
		{"range too large", "[[mapping]]\nip = \"192.168.1.1\"\nports = \"1-2000\"\n", "maximum"},
		{"external overflow", "[[mapping]]\nip = \"192.168.1.1\"\nports = \"1-3\"\nexternal_port = 65534\n", "exceeds 65535"},
		{"negative lease", "[[mapping]]\nip = \"192.168.1.1\"\nport = 80\nlease = -1\n", "negative"},
		{"bad toml", "[[mapping]\nip = 1\n", "parse TOML"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.toml))
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
		})
	}
}

func TestLoadFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "igdmap.toml")
	content := []byte("[[mapping]]\nip = \"192.168.1.9\"\nport = 22\nprotocol = \"TCP\"\n")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	mappings, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(mappings) != 1 || mappings[0].InternalPort != 22 {
		t.Fatalf("got %+v", mappings)
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "missing.toml"))
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestParseOmittedIPUsesAutoLocalAddress(t *testing.T) {
	mappings, err := Parse([]byte(`
[[mapping]]
port = 8080
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(mappings) != 1 || !mappings[0].AutoIP || mappings[0].InternalIP != "" {
		t.Fatalf("got %+v", mappings)
	}
	if !NeedsLocalIP(mappings) {
		t.Fatal("expected omitted ip to need a local address")
	}
	filled, err := ApplyLocalIP(mappings, "192.168.1.44")
	if err != nil {
		t.Fatal(err)
	}
	if filled[0].InternalIP != "192.168.1.44" || !filled[0].AutoIP {
		t.Fatalf("filled %+v", filled[0])
	}
}

func TestParseFileDefaultIPAndOverride(t *testing.T) {
	mappings, err := Parse([]byte(`
ip = "10.0.0.8"

[[mapping]]
port = 80

[[mapping]]
ip = "10.0.0.9"
port = 81
`))
	if err != nil {
		t.Fatal(err)
	}
	if mappings[0].InternalIP != "10.0.0.8" || mappings[0].AutoIP {
		t.Fatalf("file default: %+v", mappings[0])
	}
	if mappings[1].InternalIP != "10.0.0.9" || mappings[1].AutoIP {
		t.Fatalf("override: %+v", mappings[1])
	}
	if NeedsLocalIP(mappings) {
		t.Fatal("file-level ip should not require local lookup")
	}
}

func TestApplyLocalIPLeavesExplicitAddresses(t *testing.T) {
	mappings, err := Parse([]byte(`
[[mapping]]
ip = "192.168.1.10"
port = 8080

[[mapping]]
port = 9090
`))
	if err != nil {
		t.Fatal(err)
	}
	filled, err := ApplyLocalIP(mappings, "10.1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	if filled[0].InternalIP != "192.168.1.10" {
		t.Fatalf("explicit ip changed: %+v", filled[0])
	}
	if filled[1].InternalIP != "10.1.2.3" {
		t.Fatalf("auto ip: %+v", filled[1])
	}
}

func TestApplyLocalIPRejectsMissingAddress(t *testing.T) {
	mappings, err := Parse([]byte("[[mapping]]\nport = 80\n"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = ApplyLocalIP(mappings, "")
	if err == nil || !strings.Contains(err.Error(), "local IPv4") {
		t.Fatalf("error %v", err)
	}
}
