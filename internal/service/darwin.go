//go:build darwin

package service

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Install writes and loads the launchd daemon.
func Install(spec Spec) error {
	if err := requireElevated(); err != nil {
		return err
	}
	if err := os.WriteFile(LaunchdPlistPath(), []byte(LaunchdPlist(spec)), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", LaunchdPlistPath(), err)
	}
	_ = runCmd("launchctl", "bootout", "system/"+LaunchdLabel)
	if err := runCmd("launchctl", "bootstrap", "system", LaunchdPlistPath()); err != nil {
		if loadErr := runCmd("launchctl", "load", "-w", LaunchdPlistPath()); loadErr != nil {
			return err
		}
	}
	_ = runCmd("launchctl", "enable", "system/"+LaunchdLabel)
	_ = runCmd("launchctl", "kickstart", "-k", "system/"+LaunchdLabel)
	return nil
}

// Uninstall unloads the launchd daemon and removes the plist.
func Uninstall() error {
	if err := requireElevated(); err != nil {
		return err
	}
	_ = runCmd("launchctl", "bootout", "system/"+LaunchdLabel)
	_ = runCmd("launchctl", "unload", "-w", LaunchdPlistPath())
	if err := os.Remove(LaunchdPlistPath()); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove %s: %w", LaunchdPlistPath(), err)
	}
	return nil
}

// Start starts the installed launchd daemon.
func Start() error {
	if err := requireElevated(); err != nil {
		return err
	}
	if err := runCmd("launchctl", "kickstart", "system/"+LaunchdLabel); err != nil {
		return runCmd("launchctl", "load", "-w", LaunchdPlistPath())
	}
	return nil
}

// Stop stops the installed launchd daemon.
func Stop() error {
	if err := requireElevated(); err != nil {
		return err
	}
	if err := runCmd("launchctl", "kill", "SIGTERM", "system/"+LaunchdLabel); err != nil {
		return runCmd("launchctl", "stop", LaunchdLabel)
	}
	return nil
}

// Query reports whether the launchd daemon is installed and running.
func Query() (Status, error) {
	st := Status{}
	if _, err := os.Stat(LaunchdPlistPath()); err == nil {
		st.Installed = true
	}
	out, err := exec.Command("launchctl", "print", "system/"+LaunchdLabel).CombinedOutput()
	text := string(out)
	if err == nil && strings.Contains(text, "state = running") {
		st.Running = true
		st.Detail = "running"
		return st, nil
	}
	if err != nil {
		st.Detail = strings.TrimSpace(text)
		if st.Detail == "" {
			st.Detail = "not loaded"
		}
		return st, nil
	}
	st.Detail = "loaded"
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
