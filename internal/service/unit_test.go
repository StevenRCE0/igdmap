package service

import (
	"strings"
	"testing"
	"time"
)

func TestSystemdUnitContainsAbsolutePaths(t *testing.T) {
	spec := Spec{
		Executable: "/usr/local/bin/igdmap",
		ConfigPath: "/etc/igdmap/igdmap.toml",
		Interface:  "eth0",
		Refresh:    30 * time.Second,
	}
	unit := SystemdUnit(spec)
	for _, want := range []string{
		"[Unit]",
		"After=network-online.target",
		"ExecStart=/usr/local/bin/igdmap service run --config /etc/igdmap/igdmap.toml --interface eth0 --refresh 30s",
		"WantedBy=multi-user.target",
		"TimeoutStopSec=20",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
}

func TestSystemdUnitQuotesPathsWithSpaces(t *testing.T) {
	spec := Spec{
		Executable: "/opt/igd map/igdmap",
		ConfigPath: "/etc/igd map/config.toml",
		Refresh:    DefaultRefresh,
	}
	unit := SystemdUnit(spec)
	if !strings.Contains(unit, `ExecStart="/opt/igd map/igdmap" service run --config "/etc/igd map/config.toml"`) {
		t.Fatalf("expected quoted paths:\n%s", unit)
	}
}

func TestLaunchdPlistContainsProgramArguments(t *testing.T) {
	spec := Spec{
		Executable: "/usr/local/bin/igdmap",
		ConfigPath: "/Library/Application Support/igdmap.toml",
		Interface:  "en0",
		Refresh:    45 * time.Second,
	}
	plist := LaunchdPlist(spec)
	for _, want := range []string{
		"<string>com.igdmap.daemon</string>",
		"<string>/usr/local/bin/igdmap</string>",
		"<string>service</string>",
		"<string>run</string>",
		"<string>--config</string>",
		"<string>/Library/Application Support/igdmap.toml</string>",
		"<string>--interface</string>",
		"<string>en0</string>",
		"<string>--refresh</string>",
		"<string>45s</string>",
		"<key>RunAtLoad</key>",
		"<key>KeepAlive</key>",
		"/var/log/igdmap.log",
	} {
		if !strings.Contains(plist, want) {
			t.Fatalf("plist missing %q:\n%s", want, plist)
		}
	}
}

func TestLaunchdPlistEscapesXML(t *testing.T) {
	spec := Spec{
		Executable: `/usr/local/bin/igdmap`,
		ConfigPath: `/tmp/igd&map.toml`,
		Refresh:    DefaultRefresh,
	}
	plist := LaunchdPlist(spec)
	if !strings.Contains(plist, "/tmp/igd&amp;map.toml") {
		t.Fatalf("expected escaped config path:\n%s", plist)
	}
}

func TestWindowsBinPath(t *testing.T) {
	spec := Spec{
		Executable: `C:\Program Files\igdmap\igdmap.exe`,
		ConfigPath: `C:\ProgramData\igdmap\igdmap.toml`,
		Interface:  "Ethernet",
		Refresh:    DefaultRefresh,
	}
	got := WindowsBinPath(spec)
	want := `"C:\Program Files\igdmap\igdmap.exe" service run --config C:\ProgramData\igdmap\igdmap.toml --interface Ethernet --refresh 1m0s`
	if got != want {
		t.Fatalf("bin path\n got %s\nwant %s", got, want)
	}
}

func TestRunArgsOmitsEmptyInterface(t *testing.T) {
	args := Spec{ConfigPath: "/tmp/igdmap.toml", Refresh: DefaultRefresh}.RunArgs()
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "--interface") {
		t.Fatalf("did not expect interface flag: %s", joined)
	}
}
