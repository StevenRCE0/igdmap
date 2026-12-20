// Package service installs and runs igdmap as an operating system service.
package service

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// Name is the systemd unit, launchd label suffix, and Windows service name.
	Name = "igdmap"
	// LaunchdLabel is the macOS launchd daemon label.
	LaunchdLabel = "com.igdmap.daemon"
	// DisplayName is the human-readable Windows service name.
	DisplayName = "igdmap UPnP port mappings"
	// DefaultRefresh is how often the service re-applies mappings.
	DefaultRefresh = 60 * time.Second
	// MinRefresh is the shortest allowed re-apply interval.
	MinRefresh = 10 * time.Second
)

// Spec describes an installed service instance.
type Spec struct {
	Executable string
	ConfigPath string
	Interface  string
	Location   string
	Refresh    time.Duration
}

// RunArgs returns the argv used by the service manager to start the keeper.
func (s Spec) RunArgs() []string {
	args := []string{"service", "run", "--config", s.ConfigPath}
	if strings.TrimSpace(s.Interface) != "" {
		args = append(args, "--interface", s.Interface)
	}
	if strings.TrimSpace(s.Location) != "" {
		args = append(args, "--location", s.Location)
	}
	refresh := s.Refresh
	if refresh <= 0 {
		refresh = DefaultRefresh
	}
	args = append(args, "--refresh", refresh.String())
	return args
}

// ResolveInstallPaths turns the current executable and config path into absolute paths.
func ResolveInstallPaths(configPath, iface string, refresh time.Duration) (Spec, error) {
	exe, err := os.Executable()
	if err != nil {
		return Spec{}, fmt.Errorf("resolve executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return Spec{}, fmt.Errorf("absolute executable path: %w", err)
	}

	if strings.TrimSpace(configPath) == "" {
		configPath = "igdmap.toml"
	}
	absConfig, err := filepath.Abs(configPath)
	if err != nil {
		return Spec{}, fmt.Errorf("absolute config path: %w", err)
	}
	if _, err := os.Stat(absConfig); err != nil {
		return Spec{}, fmt.Errorf("config file %s: %w", absConfig, err)
	}
	if refresh <= 0 {
		refresh = DefaultRefresh
	}
	if refresh < MinRefresh {
		return Spec{}, fmt.Errorf("refresh interval %s is shorter than %s", refresh, MinRefresh)
	}
	return Spec{
		Executable: exe,
		ConfigPath: absConfig,
		Interface:  strings.TrimSpace(iface),
		Refresh:    refresh,
	}, nil
}

func xmlEscape(s string) string {
	replacer := strings.NewReplacer(
		`&`, "&amp;",
		`<`, "&lt;",
		`>`, "&gt;",
		`"`, "&quot;",
		`'`, "&apos;",
	)
	return replacer.Replace(s)
}

func systemdQuote(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, " \t\"'\\") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}
