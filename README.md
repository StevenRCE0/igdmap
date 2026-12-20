# igdmap

`igdmap` is a multiplatform command-line tool that manages UPnP Internet Gateway Device (IGD) port mappings on a local network router.

It discovers the gateway with SSDP, then reads, adds, and deletes mappings through the IGD SOAP control URL. Builds are static Go binaries for Windows, macOS, and Linux on amd64 and arm64.

## Features

- SSDP discovery of IGD / WANIPConnection / WANPPPConnection devices
- Optional network interface selection by name or IPv4 address for SSDP and router HTTP
- TOML configuration of internal IPs, ports, ranges, protocol, external port, description, and lease
- Optional mapping `ip`: omitted entries use this machine's IPv4 address on the target interface
- Subcommands to apply, remove, list, show the external IP, and inspect the gateway
- Dry-run mode for apply and remove
- Background service install for systemd, launchd, and Windows Service
- Clear errors when no gateway is found or UPnP appears disabled

## Releases and install

Tagged releases (`v*`) publish archives for Windows, macOS, and Linux on amd64 and arm64:

- `igdmap-<version>-linux-amd64.tar.gz`
- `igdmap-<version>-linux-arm64.tar.gz`
- `igdmap-<version>-darwin-amd64.tar.gz`
- `igdmap-<version>-darwin-arm64.tar.gz`
- `igdmap-<version>-windows-amd64.zip`
- `igdmap-<version>-windows-arm64.zip`
- `SHA256SUMS`

Each archive contains the `igdmap` binary, this README, and `igdmap.example.toml`. Download the archive for your platform from the GitHub Releases page, verify it against `SHA256SUMS`, extract it, and put `igdmap` (or `igdmap.exe`) on your `PATH`.

```bash
# Linux example
tar -xzf igdmap-v1.0.0-linux-amd64.tar.gz
sudo install -m 0755 igdmap-v1.0.0-linux-amd64/igdmap /usr/local/bin/igdmap
igdmap version
```

```powershell
# Windows example
Expand-Archive igdmap-v1.0.0-windows-amd64.zip
.\igdmap-v1.0.0-windows-amd64\igdmap.exe version
```

## Build

Requires Go 1.22 or later.

```bash
go test ./...
go build -o igdmap ./cmd/igdmap
```

Static build of the current platform:

```bash
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X igdmap/internal/cli.version=dev" -o igdmap ./cmd/igdmap
```

Or:

```bash
make test
make build
```

## Cross-compile

`CGO_ENABLED=0` produces binaries with no runtime dependency.

```bash
# Linux
CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dist/igdmap-linux-amd64 ./cmd/igdmap
CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o dist/igdmap-linux-arm64 ./cmd/igdmap

# macOS
CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dist/igdmap-darwin-amd64 ./cmd/igdmap
CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o dist/igdmap-darwin-arm64 ./cmd/igdmap

# Windows
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dist/igdmap-windows-amd64.exe ./cmd/igdmap
CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o dist/igdmap-windows-arm64.exe ./cmd/igdmap
```

`make dist` builds all six targets into `dist/`. `make release VERSION=v1.0.0` builds the same targets with the version embedded, then writes the release archives and `SHA256SUMS` to `dist/release/`.

## Configuration file

The default config path is `igdmap.toml` in the current directory. Override it with `--config` / `-c`.

Format: TOML. Optional top-level defaults apply when a `[[mapping]]` omits the same field.

| Field | Required | Meaning |
| --- | --- | --- |
| `ip` | no | Internal client IPv4 address. If omitted, igdmap uses this machine's IPv4 address on the target interface |
| `port` | one of `port` / `ports` | Single internal port |
| `ports` | one of `port` / `ports` | Single port or inclusive range `START-END` (max 1024 ports) |
| `protocol` | no | `TCP` or `UDP` (default `TCP`) |
| `external_port` | no | External port, or start of the external range (default: same as internal) |
| `description` | no | Mapping description (default `igdmap`) |
| `lease` | no | Lease in seconds; `0` means permanent (default) |

When `ip` is omitted, the target interface is the one selected with `--interface` / `-i`. If that flag is omitted, igdmap uses the interface that answered SSDP discovery, or otherwise the default-route interface. If the address cannot be determined, apply and the background service fail with an error. An explicit `ip` is used as written and is not replaced.

The background service looks up the local address again on every refresh. If the interface address changed, it replaces the mapping with the new local IP and removes the stale entry that pointed at the previous address.

Example:

```toml
# Optional defaults for every mapping
# ip = "192.168.1.10"
protocol = "TCP"
lease = 0
description = "igdmap"

[[mapping]]
port = 8080
description = "web ui"

[[mapping]]
ip = "192.168.1.10"
port = 8081
description = "lan host"

[[mapping]]
ip = "192.168.1.20"
port = 27015
protocol = "UDP"
external_port = 27015
description = "game"
lease = 3600

[[mapping]]
ip = "192.168.1.30"
ports = "5000-5004"
external_port = 15000
description = "media"
```

A copy of this example is in `igdmap.example.toml`.

## Usage

```bash
# Discover the gateway on the default-route interface(s)
igdmap discover

# Bind SSDP and router HTTP to a specific interface name or local IPv4 address
igdmap discover --interface eth0
igdmap discover -i 192.168.1.42

# Show the router's external IP
igdmap external-ip

# List current mappings
igdmap list

# Preview, then apply mappings from the config file
igdmap apply --config igdmap.toml --dry-run
igdmap apply --config igdmap.toml

# Remove the mappings listed in the config file
igdmap remove --config igdmap.toml

# Skip SSDP and talk to a known device description URL
igdmap list --location http://192.168.1.1:5000/rootDesc.xml

# Install and control the background mapping service
sudo igdmap service install --config /etc/igdmap/igdmap.toml --interface eth0
sudo igdmap service status
sudo igdmap service stop
sudo igdmap service start
sudo igdmap service uninstall
```

Global flags:

```
-c, --config PATH       Config file (default igdmap.toml)
-i, --interface NAME    Network interface name or IPv4 address for SSDP and router HTTP
    --location URL      Skip SSDP and use this device description URL
    --timeout DURATION  SSDP wait time (default 3s)
-n, --dry-run           Show apply/remove actions without changing the router
-v, --verbose           Print discovery details
-h, --help              Show help
```

When `--interface` is omitted, SSDP is sent on the default-route interface(s). If every default-route interface is a tunnel or point-to-point link such as `utun`, `igdmap` uses the physical LAN interfaces instead, because the UPnP gateway is on the LAN even when a VPN owns the default and multicast routes. If no default route can be determined, `igdmap` falls back to the interface used for outbound IPv4 traffic. An explicit `--interface` is always used as given.

SSDP M-SEARCH and HTTP requests to the router are pinned to the selected interface device, not only to its IPv4 address. On macOS this uses `IP_BOUND_IF` and `IP_MULTICAST_IF`. On Linux it uses `IP_MULTICAST_IF` and `SO_BINDTODEVICE`, with `IP_UNICAST_IF` when device binding is not permitted. On Windows it uses `IP_UNICAST_IF` and `IP_MULTICAST_IF`. If pinning fails, `igdmap` reports an error. On Linux, if device binding is skipped because of missing privileges, `-v` prints a warning.

HTTP requests to the router, including the device-description fetch and SOAP calls, originate from the IPv4 address of the target interface: `--interface` when set, otherwise the interface that answered SSDP discovery, otherwise the default-route interface. `--location` uses the same rule, so an explicit `--interface` still binds those requests. These LAN requests do not use `HTTP_PROXY` or `HTTPS_PROXY`. If the chosen local address cannot be bound, `igdmap` reports an error instead of sending the request from another interface. With `-v`, discovery and HTTP output include the interface name and index they are pinned to.

Mappings that omit `ip` use the IPv4 address of `--interface` when that flag is set. Otherwise they use the address of the interface that discovered the gateway, or the default-route interface when `--location` skips SSDP.

## Service commands

`igdmap` can run in the background and keep the config mappings in place:

```bash
igdmap service install [--config PATH] [--interface NAME] [--refresh DURATION]
igdmap service uninstall
igdmap service start
igdmap service stop
igdmap service status
igdmap service run [--config PATH] [--interface NAME]
```

`install` stores the absolute path of the current executable and of `--config` (default `igdmap.toml` in the current directory). `--interface` is stored as given. The installed service runs `igdmap service run`, which:

- applies every mapping from the config file
- re-applies mappings on a timer so finite leases are renewed and mappings survive a router reboot
- re-resolves omitted mapping IPs on every refresh, and replaces a mapping when the interface IPv4 address changes
- re-applies mappings when the selected interface or its IPv4 address changes
- removes those mappings when the service is stopped

The default refresh interval is 60 seconds. If a mapping uses a finite lease, the interval is shortened to half that lease, but not below 10 seconds.

Platform backends:

- Linux: systemd unit `/etc/systemd/system/igdmap.service`
- macOS: launchd daemon `/Library/LaunchDaemons/com.igdmap.daemon.plist`
- Windows: Service Control Manager service named `igdmap`, started through the Windows service API

`install`, `uninstall`, `start`, and `stop` require root on Linux and macOS, or an elevated Administrator prompt on Windows. `status` can be run without elevation. `service run` is the foreground keeper used by the service manager and can also be started manually for debugging.

On Windows, service output is appended to `%ProgramData%\igdmap\service.log`. On macOS, launchd writes to `/var/log/igdmap.log`. On Linux, use `journalctl -u igdmap`.

Keep the installed binary and config file at the stored absolute paths. Re-run `service install` after moving either file.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Success |
| 1 | Config or general error |
| 2 | No UPnP gateway found, or UPnP appears disabled |
| 3 | SOAP / mapping operation failed |
| 4 | Usage error |

If discovery times out, `igdmap` reports that no UPnP Internet Gateway Device was found and notes that the router may have UPnP disabled or that the host may not be on the same LAN.

## Notes

- The router must have UPnP IGD enabled.
- SSDP uses UDP multicast `239.255.255.250:1900`. Host firewalls must allow the unicast replies.
- Some gateways accept only permanent leases (`lease = 0`). `igdmap` retries with a permanent lease when the router returns UPnP error 725.
- Port ranges are expanded into one mapping per port.
- `remove` is idempotent: deleting a mapping that is already absent succeeds.

## Tests

```bash
go test ./...
```

Unit tests cover TOML parsing, SSDP and SOAP message handling, device-description parsing, systemd/launchd service definitions, and the mapping keeper. Discovery and mapping flows run against an in-process mock IGD and a local SSDP responder, so a real router is not required.
