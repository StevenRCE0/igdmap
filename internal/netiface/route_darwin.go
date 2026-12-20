//go:build darwin

package netiface

import (
	"os/exec"
)

func defaultRouteNames() ([]string, error) {
	cmd := exec.Command("route", "-n", "get", "default")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return parseDarwinRouteGet(out), nil
}
