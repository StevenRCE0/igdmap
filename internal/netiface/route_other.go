//go:build !linux && !darwin && !windows

package netiface

func defaultRouteNames() ([]string, error) {
	return nil, nil
}
