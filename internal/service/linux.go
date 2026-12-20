//go:build linux

package service

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Install writes and enables the systemd unit, then starts the service.
func Install(spec Spec) error {
	if err := requireElevated(); err != nil {
		return err
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return fmt.Errorf("systemctl not found; igdmap service install requires systemd")
	}
	if err := os.WriteFile(SystemdUnitPath(), []byte(SystemdUnit(spec)), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", SystemdUnitPath(), err)
	}
	if err := runCmd("systemctl", "daemon-reload"); err != nil {
		return err
	}
	if err := runCmd("systemctl", "enable", Name+".service"); err != nil {
		return err
	}
	if err := runCmd("systemctl", "restart", Name+".service"); err != nil {
		return err
	}
	return nil
}

// Uninstall stops the service and removes the systemd unit.
func Uninstall() error {
	if err := requireElevated(); err != nil {
		return err
	}
	_ = runCmd("systemctl", "stop", Name+".service")
	_ = runCmd("systemctl", "disable", Name+".service")
	if err := os.Remove(SystemdUnitPath()); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove %s: %w", SystemdUnitPath(), err)
	}
	_ = runCmd("systemctl", "daemon-reload")
	_ = runCmd("systemctl", "reset-failed", Name+".service")
	return nil
}

// Start starts the installed systemd service.
func Start() error {
	if err := requireElevated(); err != nil {
		return err
	}
	return runCmd("systemctl", "start", Name+".service")
}

// Stop stops the installed systemd service.
func Stop() error {
	if err := requireElevated(); err != nil {
		return err
	}
	return runCmd("systemctl", "stop", Name+".service")
}

// Query reports whether the systemd unit is installed and running.
func Query() (Status, error) {
	st := Status{}
	if _, err := os.Stat(SystemdUnitPath()); err == nil {
		st.Installed = true
	}
	out, err := exec.Command("systemctl", "is-active", Name+".service").CombinedOutput()
	state := strings.TrimSpace(string(out))
	if state == "active" {
		st.Running = true
	}
	if state == "" && err != nil {
		st.Detail = err.Error()
	} else {
		st.Detail = state
	}
	return st, nil
}

func runCmd(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), msg)
	}
	return nil
}
