package main

import (
	"os"

	"igdmap/internal/cli"
	"igdmap/internal/service"
)

func main() {
	if code, handled := service.MaybeRunWindowsService(); handled {
		os.Exit(code)
	}
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
