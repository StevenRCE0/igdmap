//go:build !unix && !windows

package service

func IsElevated() bool {
	return false
}

func elevateMessage() string {
	return "this command requires administrator privileges"
}
