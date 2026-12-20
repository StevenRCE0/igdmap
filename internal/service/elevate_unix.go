//go:build unix

package service

import "os"

// IsElevated reports whether the process has root privileges.
func IsElevated() bool {
	return os.Geteuid() == 0
}

func elevateMessage() string {
	return "this command requires root privileges; re-run with sudo"
}
