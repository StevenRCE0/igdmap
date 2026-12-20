package service

import (
	"fmt"
	"strings"
)

// SystemdUnit returns a systemd service unit for the given spec.
func SystemdUnit(spec Spec) string {
	var exec []string
	exec = append(exec, systemdQuote(spec.Executable))
	for _, arg := range spec.RunArgs() {
		exec = append(exec, systemdQuote(arg))
	}
	var b strings.Builder
	b.WriteString("[Unit]\n")
	b.WriteString("Description=igdmap UPnP IGD port mappings\n")
	b.WriteString("After=network-online.target\n")
	b.WriteString("Wants=network-online.target\n")
	b.WriteString("\n")
	b.WriteString("[Service]\n")
	b.WriteString("Type=simple\n")
	b.WriteString("ExecStart=")
	b.WriteString(strings.Join(exec, " "))
	b.WriteString("\n")
	b.WriteString("Restart=on-failure\n")
	b.WriteString("RestartSec=5\n")
	b.WriteString("TimeoutStopSec=20\n")
	b.WriteString("KillMode=mixed\n")
	b.WriteString("\n")
	b.WriteString("[Install]\n")
	b.WriteString("WantedBy=multi-user.target\n")
	return b.String()
}

// LaunchdPlist returns a launchd daemon property list for the given spec.
func LaunchdPlist(spec Spec) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString("<plist version=\"1.0\">\n")
	b.WriteString("<dict>\n")
	b.WriteString("  <key>Label</key>\n")
	b.WriteString("  <string>" + xmlEscape(LaunchdLabel) + "</string>\n")
	b.WriteString("  <key>ProgramArguments</key>\n")
	b.WriteString("  <array>\n")
	b.WriteString("    <string>" + xmlEscape(spec.Executable) + "</string>\n")
	for _, arg := range spec.RunArgs() {
		b.WriteString("    <string>" + xmlEscape(arg) + "</string>\n")
	}
	b.WriteString("  </array>\n")
	b.WriteString("  <key>RunAtLoad</key>\n")
	b.WriteString("  <true/>\n")
	b.WriteString("  <key>KeepAlive</key>\n")
	b.WriteString("  <true/>\n")
	b.WriteString("  <key>StandardOutPath</key>\n")
	b.WriteString("  <string>/var/log/igdmap.log</string>\n")
	b.WriteString("  <key>StandardErrorPath</key>\n")
	b.WriteString("  <string>/var/log/igdmap.log</string>\n")
	b.WriteString("</dict>\n")
	b.WriteString("</plist>\n")
	return b.String()
}

// WindowsBinPath returns the ImagePath value stored by the service control manager.
func WindowsBinPath(spec Spec) string {
	parts := []string{quoteWindowsArg(spec.Executable)}
	for _, arg := range spec.RunArgs() {
		parts = append(parts, quoteWindowsArg(arg))
	}
	return strings.Join(parts, " ")
}

func quoteWindowsArg(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, " \t\"") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

// SystemdUnitPath is the installed systemd unit file path.
func SystemdUnitPath() string {
	return "/etc/systemd/system/igdmap.service"
}

// LaunchdPlistPath is the installed launchd daemon plist path.
func LaunchdPlistPath() string {
	return "/Library/LaunchDaemons/" + LaunchdLabel + ".plist"
}

// ErrNotElevated is returned when install/uninstall/start/stop needs admin rights.
func ErrNotElevated() error {
	return fmt.Errorf("%s", elevateMessage())
}
