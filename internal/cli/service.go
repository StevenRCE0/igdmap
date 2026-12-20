package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"igdmap/internal/config"
	"igdmap/internal/service"
)

func (a *app) service(rest []string) int {
	if a.opts.help || len(rest) == 0 || rest[0] == "help" {
		printServiceHelp(a.stdout)
		if len(rest) == 0 && !a.opts.help {
			return ExitUsage
		}
		return ExitOK
	}
	switch rest[0] {
	case "install":
		return a.serviceInstall()
	case "uninstall", "remove":
		return a.serviceUninstall()
	case "start":
		return a.serviceStart()
	case "stop":
		return a.serviceStop()
	case "status":
		return a.serviceStatus()
	case "run":
		return a.serviceRun()
	default:
		fmt.Fprintf(a.stderr, "error: unknown service command %q\n", rest[0])
		fmt.Fprintf(a.stderr, "Try 'igdmap service --help' for usage.\n")
		return ExitUsage
	}
}

func (a *app) serviceInstall() int {
	spec, err := service.ResolveInstallPaths(a.opts.configPath, a.opts.iface, a.opts.refresh)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: %v\n", err)
		return ExitError
	}
	mappings, err := config.Load(spec.ConfigPath)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: %v\n", err)
		return ExitError
	}
	spec.Refresh = service.RefreshForMappings(mappings, a.opts.refresh)
	spec.Location = a.opts.location
	if err := service.Install(spec); err != nil {
		fmt.Fprintf(a.stderr, "error: %v\n", err)
		return ExitError
	}
	fmt.Fprintf(a.stdout, "installed %s service\n", service.Name)
	fmt.Fprintf(a.stdout, "executable: %s\n", spec.Executable)
	fmt.Fprintf(a.stdout, "config: %s\n", spec.ConfigPath)
	if spec.Interface != "" {
		fmt.Fprintf(a.stdout, "interface: %s\n", spec.Interface)
	}
	fmt.Fprintf(a.stdout, "refresh: %s\n", spec.Refresh)
	return ExitOK
}

func (a *app) serviceUninstall() int {
	if err := service.Uninstall(); err != nil {
		fmt.Fprintf(a.stderr, "error: %v\n", err)
		return ExitError
	}
	fmt.Fprintf(a.stdout, "uninstalled %s service\n", service.Name)
	return ExitOK
}

func (a *app) serviceStart() int {
	if err := service.Start(); err != nil {
		fmt.Fprintf(a.stderr, "error: %v\n", err)
		return ExitError
	}
	fmt.Fprintf(a.stdout, "started %s service\n", service.Name)
	return ExitOK
}

func (a *app) serviceStop() int {
	if err := service.Stop(); err != nil {
		fmt.Fprintf(a.stderr, "error: %v\n", err)
		return ExitError
	}
	fmt.Fprintf(a.stdout, "stopped %s service\n", service.Name)
	return ExitOK
}

func (a *app) serviceStatus() int {
	st, err := service.Query()
	if err != nil {
		fmt.Fprintf(a.stderr, "error: %v\n", err)
		return ExitError
	}
	installed := "no"
	if st.Installed {
		installed = "yes"
	}
	running := "no"
	if st.Running {
		running = "yes"
	}
	fmt.Fprintf(a.stdout, "service: %s\n", service.Name)
	fmt.Fprintf(a.stdout, "installed: %s\n", installed)
	fmt.Fprintf(a.stdout, "running: %s\n", running)
	if st.Detail != "" {
		fmt.Fprintf(a.stdout, "detail: %s\n", st.Detail)
	}
	if !st.Installed {
		return ExitError
	}
	return ExitOK
}

func (a *app) serviceRun() int {
	configPath := a.opts.configPath
	if configPath == "" {
		configPath = defaultConfigPath
	}
	keeper := &service.Keeper{
		ConfigPath: configPath,
		Interface:  a.opts.iface,
		Location:   a.opts.location,
		SearchAddr: a.opts.searchAddr,
		Refresh:    a.opts.refresh,
		Timeout:    a.opts.timeout,
		Log:        a.stderr,
	}
	if mappings, err := config.Load(configPath); err == nil {
		keeper.Refresh = service.RefreshForMappings(mappings, a.opts.refresh)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := keeper.Run(ctx); err != nil {
		fmt.Fprintf(a.stderr, "error: %v\n", err)
		return ExitError
	}
	return ExitOK
}

func printServiceHelp(w interface{ Write([]byte) (int, error) }) {
	fmt.Fprint(w, `igdmap service manages a background mapping service.

Usage:
  igdmap service <command> [flags]

Commands:
  install     Install and start the OS service
  uninstall   Stop and remove the OS service
  start       Start the installed service
  stop        Stop the installed service
  status      Show whether the service is installed and running
  run         Run the mapping keeper in the foreground

The service applies mappings from the config file, re-applies them periodically
to renew finite leases, re-applies after a network change, and removes the
mappings when the service stops.

install, uninstall, start, and stop require root on Linux/macOS or Administrator
on Windows. --config and --interface are stored as absolute paths / values in
the service definition.

Platform backends:
  Linux    systemd unit /etc/systemd/system/igdmap.service
  macOS    launchd daemon /Library/LaunchDaemons/com.igdmap.daemon.plist
  Windows  Service Control Manager service named igdmap
`)
}
