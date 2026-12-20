// Package cli implements the igdmap command-line interface.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"igdmap/internal/config"
	"igdmap/internal/igd"
	"igdmap/internal/netiface"
	"igdmap/internal/service"
	"igdmap/internal/ssdp"
)

const (
	ExitOK        = 0
	ExitError     = 1
	ExitNoGateway = 2
	ExitSOAP      = 3
	ExitUsage     = 4

	defaultConfigPath = "igdmap.toml"
)

// version is overridden at release build time with:
//
//	-ldflags "-X igdmap/internal/cli.version=v1.2.3"
var version = "dev"

// Run executes the CLI and returns a process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	opts, cmd, rest, err := parseArgs(args)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		fmt.Fprintf(stderr, "Try 'igdmap --help' for usage.\n")
		return ExitUsage
	}
	if opts.help || cmd == "help" {
		if cmd == "service" || (len(rest) > 0 && rest[0] == "service") {
			printServiceHelp(stdout)
			return ExitOK
		}
		printHelp(stdout)
		return ExitOK
	}
	if cmd == "" {
		printHelp(stderr)
		return ExitUsage
	}
	if cmd == "version" {
		fmt.Fprintf(stdout, "igdmap %s\n", version)
		return ExitOK
	}

	app := &app{opts: opts, stdout: stdout, stderr: stderr}
	return app.run(cmd, rest)
}

type options struct {
	configPath string
	iface      string
	location   string
	searchAddr string
	timeout    time.Duration
	refresh    time.Duration
	dryRun     bool
	verbose    bool
	help       bool
}

type app struct {
	opts   options
	stdout io.Writer
	stderr io.Writer
}

func (a *app) run(cmd string, rest []string) int {
	switch cmd {
	case "apply", "add":
		return a.apply()
	case "remove", "delete":
		return a.remove()
	case "list":
		return a.list()
	case "external-ip", "ip":
		return a.externalIP()
	case "discover":
		return a.discover()
	case "service":
		return a.service(rest)
	default:
		fmt.Fprintf(a.stderr, "error: unknown command %q\n", cmd)
		fmt.Fprintf(a.stderr, "Try 'igdmap --help' for usage.\n")
		return ExitUsage
	}
}

func (a *app) apply() int {
	mappings, err := a.loadMappings()
	if err != nil {
		fmt.Fprintf(a.stderr, "error: %v\n", err)
		return ExitError
	}
	client, code := a.connect()
	if code != ExitOK {
		return code
	}
	mappings, err = a.resolveMappingIPs(mappings, client)
	if err != nil {
		fmt.Fprintf(a.stderr, "error: %v\n", err)
		return ExitError
	}
	ctx, cancel := a.httpContext()
	defer cancel()

	failed := 0
	for _, m := range mappings {
		line := formatMapping(m)
		if a.opts.dryRun {
			fmt.Fprintf(a.stdout, "dry-run: would add %s\n", line)
			continue
		}
		req := igd.PortMapping{
			InternalIP:   m.InternalIP,
			InternalPort: m.InternalPort,
			ExternalPort: m.ExternalPort,
			Protocol:     m.Protocol,
			Description:  m.Description,
			Lease:        m.Lease,
		}
		var err error
		if m.AutoIP {
			err = client.ReplacePortMapping(ctx, req)
		} else {
			err = client.AddPortMapping(ctx, req)
		}
		if err != nil {
			failed++
			fmt.Fprintf(a.stderr, "error: add %s: %v\n", line, err)
			continue
		}
		fmt.Fprintf(a.stdout, "added %s\n", line)
	}
	if a.opts.dryRun {
		fmt.Fprintf(a.stdout, "dry-run: %d mapping(s) would be added on %s\n", len(mappings), gatewayLabel(client.Gateway))
		return ExitOK
	}
	if failed > 0 {
		fmt.Fprintf(a.stderr, "error: %d of %d mapping(s) failed\n", failed, len(mappings))
		return ExitSOAP
	}
	return ExitOK
}

func (a *app) remove() int {
	mappings, err := a.loadMappings()
	if err != nil {
		fmt.Fprintf(a.stderr, "error: %v\n", err)
		return ExitError
	}
	client, code := a.connect()
	if code != ExitOK {
		return code
	}
	ctx, cancel := a.httpContext()
	defer cancel()

	failed := 0
	seen := map[string]bool{}
	for _, m := range mappings {
		key := m.Protocol + "/" + strconv.Itoa(m.ExternalPort)
		if seen[key] {
			continue
		}
		seen[key] = true
		line := fmt.Sprintf("%s external %d", m.Protocol, m.ExternalPort)
		if a.opts.dryRun {
			fmt.Fprintf(a.stdout, "dry-run: would remove %s\n", line)
			continue
		}
		if err := client.DeletePortMapping(ctx, m.ExternalPort, m.Protocol); err != nil {
			failed++
			fmt.Fprintf(a.stderr, "error: remove %s: %v\n", line, err)
			continue
		}
		fmt.Fprintf(a.stdout, "removed %s\n", line)
	}
	if a.opts.dryRun {
		fmt.Fprintf(a.stdout, "dry-run: mapping(s) would be removed on %s\n", gatewayLabel(client.Gateway))
		return ExitOK
	}
	if failed > 0 {
		fmt.Fprintf(a.stderr, "error: %d mapping(s) failed to remove\n", failed)
		return ExitSOAP
	}
	return ExitOK
}

func (a *app) list() int {
	client, code := a.connect()
	if code != ExitOK {
		return code
	}
	ctx, cancel := a.httpContext()
	defer cancel()
	entries, err := client.ListPortMappings(ctx)
	if err != nil {
		return a.failOp("list port mappings", err)
	}
	if len(entries) == 0 {
		fmt.Fprintln(a.stdout, "no port mappings")
		return ExitOK
	}
	w := tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PROTO\tEXT\tINTERNAL\tLEASE\tENABLED\tDESCRIPTION")
	for _, e := range entries {
		enabled := "no"
		if e.Enabled {
			enabled = "yes"
		}
		fmt.Fprintf(w, "%s\t%d\t%s:%d\t%d\t%s\t%s\n",
			e.Protocol, e.ExternalPort, e.InternalClient, e.InternalPort, e.LeaseDuration, enabled, e.Description)
	}
	_ = w.Flush()
	return ExitOK
}

func (a *app) externalIP() int {
	client, code := a.connect()
	if code != ExitOK {
		return code
	}
	ctx, cancel := a.httpContext()
	defer cancel()
	ip, err := client.ExternalIP(ctx)
	if err != nil {
		return a.failOp("get external IP", err)
	}
	fmt.Fprintln(a.stdout, ip)
	return ExitOK
}

func (a *app) discover() int {
	client, code := a.connect()
	if code != ExitOK {
		return code
	}
	gw := client.Gateway
	fmt.Fprintf(a.stdout, "name: %s\n", emptyDash(gw.FriendlyName))
	fmt.Fprintf(a.stdout, "manufacturer: %s\n", emptyDash(gw.Manufacturer))
	fmt.Fprintf(a.stdout, "model: %s\n", emptyDash(gw.ModelName))
	fmt.Fprintf(a.stdout, "location: %s\n", gw.Location)
	fmt.Fprintf(a.stdout, "control: %s\n", gw.ControlURL)
	fmt.Fprintf(a.stdout, "service: %s\n", gw.ServiceType)
	if gw.Interface != "" {
		fmt.Fprintf(a.stdout, "interface: %s\n", gw.Interface)
	}
	if gw.LocalIP != "" {
		fmt.Fprintf(a.stdout, "local-ip: %s\n", gw.LocalIP)
	}
	return ExitOK
}

func (a *app) loadMappings() ([]config.Mapping, error) {
	path := a.opts.configPath
	if path == "" {
		path = defaultConfigPath
	}
	return config.Load(path)
}

func (a *app) resolveMappingIPs(mappings []config.Mapping, client *igd.Client) ([]config.Mapping, error) {
	if !config.NeedsLocalIP(mappings) {
		return mappings, nil
	}
	discovered := ""
	if client != nil && client.Gateway != nil {
		discovered = client.Gateway.LocalIP
	}
	localIP, err := netiface.TargetIPv4(a.opts.iface, discovered)
	if err != nil {
		return nil, err
	}
	if a.opts.verbose {
		fmt.Fprintf(a.stderr, "using local IP %s for mappings that omit ip\n", localIP)
	}
	return config.ApplyLocalIP(mappings, localIP)
}

func (a *app) connect() (*igd.Client, int) {
	ctx, cancel := a.httpContext()
	defer cancel()

	gw, httpClient, err := a.findGateway(ctx)
	if err != nil {
		return nil, a.failGateway(err)
	}
	if a.opts.verbose {
		fmt.Fprintf(a.stderr, "gateway: %s control=%s\n", gatewayLabel(gw), gw.ControlURL)
		if gw.Interface != "" || gw.LocalIP != "" {
			fmt.Fprintf(a.stderr, "HTTP pinned to interface %s (%s)\n", emptyDash(gw.Interface), emptyDash(gw.LocalIP))
		}
	}
	return igd.NewClient(gw, httpClient), ExitOK
}

func (a *app) boundHTTPClient(discoveredIP string) (*http.Client, string, error) {
	iface, err := netiface.TargetInterface(a.opts.iface, discoveredIP)
	if err != nil {
		return nil, "", err
	}
	localIP := iface.IP.To4().String()
	client, warning, err := igd.NewPinnedHTTPClient(10*time.Second, localIP, iface)
	if err != nil {
		return nil, "", err
	}
	if a.opts.verbose {
		fmt.Fprintf(a.stderr, "HTTP pinned to interface %s index %d (%s)\n", iface.Name, iface.Index, localIP)
		if warning != "" {
			fmt.Fprintf(a.stderr, "HTTP: %s\n", warning)
		}
	}
	return client, localIP, nil
}

func (a *app) findGateway(ctx context.Context) (*igd.Gateway, *http.Client, error) {
	if a.opts.location != "" {
		httpClient, localIP, err := a.boundHTTPClient("")
		if err != nil {
			return nil, nil, err
		}
		gw, err := igd.FetchGateway(ctx, a.opts.location, httpClient)
		if err != nil {
			return nil, nil, err
		}
		gw.LocalIP = localIP
		if iface, ifaceErr := netiface.TargetInterface(a.opts.iface, localIP); ifaceErr == nil {
			gw.Interface = iface.Name
		}
		return gw, httpClient, nil
	}

	ifaces, err := netiface.Resolve(a.opts.iface)
	if err != nil {
		return nil, nil, err
	}
	if a.opts.verbose {
		for _, iface := range ifaces {
			fmt.Fprintf(a.stderr, "using interface %s (%s)\n", iface.Name, iface.IP)
		}
	}

	timeout := a.opts.timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	discoverCtx, cancel := context.WithTimeout(ctx, timeout+time.Second)
	defer cancel()

	var verbose io.Writer
	if a.opts.verbose {
		verbose = a.stderr
	}
	found, err := ssdp.Discover(discoverCtx, ssdp.Options{
		Interfaces: ifaces,
		Timeout:    timeout,
		SearchAddr: a.opts.searchAddr,
		Verbose:    verbose,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v. The router may have UPnP disabled, or this host may not be on the same LAN", igd.ErrNoGateway, err)
	}

	var lastErr error
	for _, item := range found {
		httpClient, localIP, bindErr := a.boundHTTPClient(item.LocalIP)
		if bindErr != nil {
			return nil, nil, bindErr
		}
		gw, fetchErr := igd.FetchGateway(ctx, item.Location, httpClient)
		if fetchErr != nil {
			lastErr = fetchErr
			if a.opts.verbose {
				fmt.Fprintf(a.stderr, "skip %s: %v\n", item.Location, fetchErr)
			}
			continue
		}
		gw.Interface = item.Interface
		gw.LocalIP = localIP
		return gw, httpClient, nil
	}
	if lastErr != nil {
		return nil, nil, fmt.Errorf("%w: SSDP replies were received but no usable IGD control URL was found: %v", igd.ErrNoGateway, lastErr)
	}
	return nil, nil, fmt.Errorf("%w: SSDP replies did not include a usable LOCATION", igd.ErrNoGateway)
}

func (a *app) failGateway(err error) int {
	switch {
	case errors.Is(err, igd.ErrNoGateway), errors.Is(err, igd.ErrNotIGD), errors.Is(err, igd.ErrUPnPDisabled):
		fmt.Fprintf(a.stderr, "error: %v\n", err)
		if !errors.Is(err, igd.ErrNoGateway) {
			fmt.Fprintf(a.stderr, "UPnP may be disabled on the router, or the gateway did not expose an IGD service.\n")
		}
		return ExitNoGateway
	default:
		fmt.Fprintf(a.stderr, "error: %v\n", err)
		return ExitError
	}
}

func (a *app) failOp(op string, err error) int {
	if errors.Is(err, igd.ErrUPnPDisabled) {
		fmt.Fprintf(a.stderr, "error: %s: %v\n", op, err)
		return ExitNoGateway
	}
	fmt.Fprintf(a.stderr, "error: %s: %v\n", op, err)
	return ExitSOAP
}

func (a *app) httpContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 15*time.Second)
}

func formatMapping(m config.Mapping) string {
	lease := "permanent"
	if m.Lease > 0 {
		lease = fmt.Sprintf("lease %ds", m.Lease)
	}
	return fmt.Sprintf("%s %s:%d -> external %d (%s, %s)",
		m.Protocol, m.InternalIP, m.InternalPort, m.ExternalPort, m.Description, lease)
}

func gatewayLabel(gw *igd.Gateway) string {
	if gw == nil {
		return "gateway"
	}
	if gw.FriendlyName != "" {
		return gw.FriendlyName
	}
	return gw.Location
}

func emptyDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func parseArgs(args []string) (options, string, []string, error) {
	opts := options{timeout: 3 * time.Second, refresh: service.DefaultRefresh}
	var cmd string
	var rest []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			if i+1 < len(args) && cmd == "" {
				cmd = args[i+1]
				rest = append(rest, args[i+2:]...)
			} else if cmd == "service" {
				rest = append(rest, args[i+1:]...)
			}
			break
		}
		if strings.HasPrefix(arg, "-") {
			name, value, hasValue := splitFlag(arg)
			switch name {
			case "-h", "--help":
				opts.help = true
			case "-n", "--dry-run":
				opts.dryRun = true
			case "-v", "--verbose":
				opts.verbose = true
			case "-c", "--config":
				v, next, err := flagValue(args, i, value, hasValue, name)
				if err != nil {
					return opts, cmd, rest, err
				}
				opts.configPath = v
				i = next
			case "-i", "--interface":
				v, next, err := flagValue(args, i, value, hasValue, name)
				if err != nil {
					return opts, cmd, rest, err
				}
				opts.iface = v
				i = next
			case "--location":
				v, next, err := flagValue(args, i, value, hasValue, name)
				if err != nil {
					return opts, cmd, rest, err
				}
				opts.location = v
				i = next
			case "--timeout":
				v, next, err := flagValue(args, i, value, hasValue, name)
				if err != nil {
					return opts, cmd, rest, err
				}
				d, err := time.ParseDuration(v)
				if err != nil {
					// Allow bare seconds.
					if secs, convErr := strconv.Atoi(v); convErr == nil {
						d = time.Duration(secs) * time.Second
					} else {
						return opts, cmd, rest, fmt.Errorf("invalid --timeout %q", v)
					}
				}
				opts.timeout = d
				i = next
			case "--refresh":
				v, next, err := flagValue(args, i, value, hasValue, name)
				if err != nil {
					return opts, cmd, rest, err
				}
				d, err := time.ParseDuration(v)
				if err != nil {
					if secs, convErr := strconv.Atoi(v); convErr == nil {
						d = time.Duration(secs) * time.Second
					} else {
						return opts, cmd, rest, fmt.Errorf("invalid --refresh %q", v)
					}
				}
				opts.refresh = d
				i = next
			case "--search-addr":
				// Hidden test flag: send SSDP to this host:port instead of multicast.
				v, next, err := flagValue(args, i, value, hasValue, name)
				if err != nil {
					return opts, cmd, rest, err
				}
				opts.searchAddr = v
				i = next
			default:
				return opts, cmd, rest, fmt.Errorf("unknown flag %s", arg)
			}
			continue
		}
		if cmd == "" {
			cmd = arg
			continue
		}
		if cmd == "service" {
			rest = append(rest, arg)
			continue
		}
		return opts, cmd, rest, fmt.Errorf("unexpected argument %q", arg)
	}
	return opts, cmd, rest, nil
}

func splitFlag(arg string) (name, value string, hasValue bool) {
	if strings.HasPrefix(arg, "--") {
		if key, val, ok := strings.Cut(arg, "="); ok {
			return key, val, true
		}
		return arg, "", false
	}
	if len(arg) > 2 && arg[1] != '-' {
		// -cfile or -ieth0
		return arg[:2], arg[2:], true
	}
	return arg, "", false
}

func flagValue(args []string, i int, value string, hasValue bool, name string) (string, int, error) {
	if hasValue {
		if value == "" {
			return "", i, fmt.Errorf("%s requires a value", name)
		}
		return value, i, nil
	}
	if i+1 >= len(args) {
		return "", i, fmt.Errorf("%s requires a value", name)
	}
	return args[i+1], i + 1, nil
}

func printHelp(w io.Writer) {
	fmt.Fprint(w, `igdmap manages UPnP IGD port mappings on the local network router.

Usage:
  igdmap [flags] <command>

Commands:
  apply, add       Add port mappings from the config file
  remove, delete   Delete port mappings listed in the config file
  list             List current port mappings on the gateway
  external-ip, ip  Show the gateway external IP address
  discover         Show the discovered UPnP gateway
  service          Install or control the background mapping service
  version          Print the program version
  help             Show this help

Flags:
  -c, --config PATH       Config file (default igdmap.toml)
  -i, --interface NAME    Network interface name or IPv4 address for SSDP and router HTTP
      --location URL      Skip SSDP and use this device description URL
      --timeout DURATION  SSDP wait time (default 3s)
      --refresh DURATION  Service re-apply interval (default 60s)
  -n, --dry-run           Show apply/remove actions without changing the router
  -v, --verbose           Print discovery details
  -h, --help              Show this help

When --interface is omitted, SSDP uses the default-route interface(s).
If that default route is a tunnel such as utun, physical LAN interfaces are used instead.
SSDP and HTTP sockets are pinned to the selected interface device.
HTTP requests to the router bind to the same target interface address.
Mappings that omit ip use this machine's IPv4 address on that target interface.
`)
}
