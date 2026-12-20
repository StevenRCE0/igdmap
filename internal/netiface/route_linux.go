//go:build linux

package netiface

import (
	"bufio"
	"os"
)

func defaultRouteNames() ([]string, error) {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseProcNetRoute(bufio.NewScanner(f))
}
