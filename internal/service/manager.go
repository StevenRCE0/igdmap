package service

import "fmt"

// Status is a snapshot of the installed service.
type Status struct {
	Installed bool
	Running   bool
	Detail    string
}

func requireElevated() error {
	if IsElevated() {
		return nil
	}
	return ErrNotElevated()
}

func unsupported() error {
	return fmt.Errorf("service management is not supported on this operating system")
}
