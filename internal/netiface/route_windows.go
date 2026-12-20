//go:build windows

package netiface

import (
	"os/exec"
)

func defaultRouteNames() ([]string, error) {
	cmd := exec.Command("route", "print", "0.0.0.0")
	out, err := cmd.Output()
	if err != nil {
		cmd = exec.Command("route", "print")
		out, err = cmd.Output()
		if err != nil {
			return nil, err
		}
	}
	return parseWindowsRoutePrint(out), nil
}
