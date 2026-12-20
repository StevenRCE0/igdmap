package netiface

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"fmt"
	"net"
	"strings"
)

func parseProcNetRoute(scanner *bufio.Scanner) ([]string, error) {
	var names []string
	seen := map[string]bool{}
	first := true
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if first {
			first = false
			if strings.HasPrefix(strings.ToLower(line), "iface") {
				continue
			}
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		iface := fields[0]
		dest := fields[1]
		flagsHex := fields[3]
		if dest != "00000000" {
			continue
		}
		flags, err := parseHexUint(flagsHex)
		if err != nil {
			continue
		}
		// RTF_UP | RTF_GATEWAY
		if flags&0x3 != 0x3 {
			continue
		}
		if !seen[iface] {
			seen[iface] = true
			names = append(names, iface)
		}
	}
	if err := scanner.Err(); err != nil {
		return names, err
	}
	return names, nil
}

func parseHexUint(s string) (uint64, error) {
	if len(s)%2 == 1 {
		s = "0" + s
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return 0, fmt.Errorf("parse hex %q: %w", s, err)
	}
	var n uint64
	for _, by := range b {
		n = n<<8 | uint64(by)
	}
	return n, nil
}

func parseDarwinRouteGet(out []byte) []string {
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "interface:") {
			name := strings.TrimSpace(strings.TrimPrefix(line, "interface:"))
			if name != "" {
				return []string{name}
			}
		}
	}
	return nil
}

func parseWindowsRoutePrint(out []byte) []string {
	var names []string
	seen := map[string]bool{}
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 4 {
			continue
		}
		if fields[0] != "0.0.0.0" || fields[1] != "0.0.0.0" {
			continue
		}
		iface := fields[3]
		if net.ParseIP(iface) == nil && iface == "" {
			continue
		}
		if !seen[iface] {
			seen[iface] = true
			names = append(names, iface)
		}
	}
	return names
}
