//go:build !linux && !darwin && !windows

package service

// Install is unsupported on this operating system.
func Install(spec Spec) error { return unsupported() }

// Uninstall is unsupported on this operating system.
func Uninstall() error { return unsupported() }

// Start is unsupported on this operating system.
func Start() error { return unsupported() }

// Stop is unsupported on this operating system.
func Stop() error { return unsupported() }

// Query is unsupported on this operating system.
func Query() (Status, error) { return Status{}, unsupported() }
