//go:build !windows

package service

// MaybeRunWindowsService is a no-op on non-Windows platforms.
func MaybeRunWindowsService() (code int, handled bool) {
	return 0, false
}
