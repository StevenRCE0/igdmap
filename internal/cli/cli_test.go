package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"igdmap/internal/mockigd"
	"igdmap/internal/service"
)

func TestHelpAndVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"--help"}, &stdout, &stderr); code != ExitOK {
		t.Fatalf("help exit %d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "apply") || !strings.Contains(stdout.String(), "--interface") || !strings.Contains(stdout.String(), "service") {
		t.Fatalf("help text: %s", stdout.String())
	}

	stdout.Reset()
	if code := Run([]string{"version"}, &stdout, &stderr); code != ExitOK {
		t.Fatalf("version exit %d", code)
	}
	if !strings.Contains(stdout.String(), "igdmap") {
		t.Fatalf("version text: %s", stdout.String())
	}
}

func TestUnknownCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"nope"}, &stdout, &stderr); code != ExitUsage {
		t.Fatalf("exit %d", code)
	}
}

func TestApplyMissingConfig(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"apply", "--config", filepath.Join(t.TempDir(), "missing.toml"), "--location", "http://127.0.0.1:1/desc.xml"}, &stdout, &stderr)
	if code != ExitError {
		t.Fatalf("exit %d stderr=%s", code, stderr.String())
	}
}

func TestNoGatewayExitCode(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"discover", "--timeout", "200ms", "--interface", "127.0.0.1", "--search-addr", "127.0.0.1:9"}, &stdout, &stderr)
	if code != ExitNoGateway {
		t.Fatalf("exit %d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(strings.ToLower(stderr.String()), "upnp") {
		t.Fatalf("expected clear UPnP error, got %s", stderr.String())
	}
}

func TestCLIAgainstMockIGD(t *testing.T) {
	srv := mockigd.Start()
	defer srv.Close()

	dir := t.TempDir()
	cfg := filepath.Join(dir, "igdmap.toml")
	content := `
[[mapping]]
ip = "192.168.1.10"
port = 8080
protocol = "TCP"
description = "web"
`
	if err := os.WriteFile(cfg, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := Run(args, &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}

	code, out, errOut := run("discover", "--location", srv.Location(), "--interface", "127.0.0.1")
	if code != ExitOK {
		t.Fatalf("discover exit %d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "Mock IGD") {
		t.Fatalf("discover output %s", out)
	}

	code, out, errOut = run("external-ip", "--location", srv.Location(), "--interface", "127.0.0.1")
	if code != ExitOK {
		t.Fatalf("external-ip exit %d stderr=%s", code, errOut)
	}
	if strings.TrimSpace(out) != "203.0.113.10" {
		t.Fatalf("external-ip %q", out)
	}

	code, out, errOut = run("apply", "--config", cfg, "--location", srv.Location(), "--interface", "127.0.0.1", "--dry-run")
	if code != ExitOK {
		t.Fatalf("dry-run exit %d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "dry-run: would add") {
		t.Fatalf("dry-run output %s", out)
	}
	if len(srv.Mappings()) != 0 {
		t.Fatal("dry-run must not change mappings")
	}

	code, out, errOut = run("apply", "--config", cfg, "--location", srv.Location(), "--interface", "127.0.0.1")
	if code != ExitOK {
		t.Fatalf("apply exit %d stderr=%s out=%s", code, errOut, out)
	}
	if len(srv.Mappings()) != 1 {
		t.Fatalf("mappings %+v", srv.Mappings())
	}

	code, out, errOut = run("list", "--location", srv.Location(), "--interface", "127.0.0.1")
	if code != ExitOK {
		t.Fatalf("list exit %d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "8080") || !strings.Contains(out, "192.168.1.10") {
		t.Fatalf("list output %s", out)
	}

	code, _, errOut = run("remove", "--config", cfg, "--location", srv.Location(), "--interface", "127.0.0.1")
	if code != ExitOK {
		t.Fatalf("remove exit %d stderr=%s", code, errOut)
	}
	if len(srv.Mappings()) != 0 {
		t.Fatalf("mappings after remove %+v", srv.Mappings())
	}
}

func TestCLIHTTPUsesInterfaceAddress(t *testing.T) {
	srv := mockigd.Start()
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	code := Run([]string{"external-ip", "--location", srv.Location(), "--interface", "127.0.0.1"}, &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("exit %d stderr=%s", code, stderr.String())
	}
	sources := srv.Sources()
	if len(sources) == 0 {
		t.Fatal("mock IGD recorded no HTTP connections")
	}
	for _, src := range sources {
		if src != "127.0.0.1" {
			t.Fatalf("source %q, want 127.0.0.1", src)
		}
	}
}

func TestCLIDiscoveryAndApply(t *testing.T) {
	srv := mockigd.Start()
	defer srv.Close()
	responder, err := mockigd.StartSSDP(srv.Location())
	if err != nil {
		t.Fatal(err)
	}
	defer responder.Close()

	dir := t.TempDir()
	cfg := filepath.Join(dir, "igdmap.toml")
	if err := os.WriteFile(cfg, []byte("[[mapping]]\nip = \"192.168.1.10\"\nports = \"9000-9001\"\nprotocol = \"UDP\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{
		"apply",
		"--config", cfg,
		"--interface", "127.0.0.1",
		"--search-addr", responder.Addr(),
		"--timeout", "800ms",
	}, &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("apply via SSDP exit %d stderr=%s out=%s", code, stderr.String(), stdout.String())
	}
	if len(srv.Mappings()) != 2 {
		t.Fatalf("expected range expansion, got %+v", srv.Mappings())
	}
}

func TestApplyOmittedIPUsesInterfaceAddress(t *testing.T) {
	srv := mockigd.Start()
	defer srv.Close()

	dir := t.TempDir()
	cfg := filepath.Join(dir, "igdmap.toml")
	if err := os.WriteFile(cfg, []byte("[[mapping]]\nport = 8080\nprotocol = \"TCP\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{
		"apply", "--config", cfg, "--location", srv.Location(),
		"--interface", "127.0.0.1", "--dry-run",
	}, &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("dry-run exit %d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "127.0.0.1:8080") {
		t.Fatalf("dry-run output %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = Run([]string{
		"apply", "--config", cfg, "--location", srv.Location(),
		"--interface", "127.0.0.1",
	}, &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("apply exit %d stderr=%s out=%s", code, stderr.String(), stdout.String())
	}
	if len(srv.Mappings()) != 1 || srv.Mappings()[0].InternalClient != "127.0.0.1" {
		t.Fatalf("mappings %+v", srv.Mappings())
	}

	stdout.Reset()
	stderr.Reset()
	code = Run([]string{
		"remove", "--config", cfg, "--location", srv.Location(),
		"--interface", "127.0.0.1",
	}, &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("remove exit %d stderr=%s", code, stderr.String())
	}
	if len(srv.Mappings()) != 0 {
		t.Fatalf("mappings after remove %+v", srv.Mappings())
	}
}

func TestApplyOmittedIPFailsWhenInterfaceUnknown(t *testing.T) {
	srv := mockigd.Start()
	defer srv.Close()

	dir := t.TempDir()
	cfg := filepath.Join(dir, "igdmap.toml")
	if err := os.WriteFile(cfg, []byte("[[mapping]]\nport = 8080\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{
		"apply", "--config", cfg, "--location", srv.Location(),
		"--interface", "definitely-not-an-iface",
	}, &stdout, &stderr)
	if code != ExitError {
		t.Fatalf("exit %d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "local IPv4") {
		t.Fatalf("expected clear local IP error, got %s", stderr.String())
	}
}

func TestApplyExplicitIPUnchanged(t *testing.T) {
	srv := mockigd.Start()
	defer srv.Close()

	dir := t.TempDir()
	cfg := filepath.Join(dir, "igdmap.toml")
	if err := os.WriteFile(cfg, []byte("[[mapping]]\nip = \"192.168.1.10\"\nport = 8080\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := Run([]string{
		"apply", "--config", cfg, "--location", srv.Location(),
		"--interface", "127.0.0.1",
	}, &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("apply exit %d stderr=%s", code, stderr.String())
	}
	if len(srv.Mappings()) != 1 || srv.Mappings()[0].InternalClient != "192.168.1.10" {
		t.Fatalf("explicit ip was not preserved: %+v", srv.Mappings())
	}
}

func TestServiceHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"service", "--help"}, &stdout, &stderr); code != ExitOK {
		t.Fatalf("exit %d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "install") || !strings.Contains(stdout.String(), "systemd") {
		t.Fatalf("service help: %s", stdout.String())
	}
}

func TestServiceInstallRequiresElevation(t *testing.T) {
	if service.IsElevated() {
		t.Skip("test requires a non-elevated process")
	}
	dir := t.TempDir()
	cfg := filepath.Join(dir, "igdmap.toml")
	if err := os.WriteFile(cfg, []byte("[[mapping]]\nip = \"192.168.1.10\"\nport = 8080\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := Run([]string{"service", "install", "--config", cfg}, &stdout, &stderr)
	if code == ExitOK {
		t.Fatal("expected install to fail without elevation or unsupported manager")
	}
	msg := strings.ToLower(stderr.String())
	if !strings.Contains(msg, "root") && !strings.Contains(msg, "administrator") && !strings.Contains(msg, "privileges") {
		t.Fatalf("expected elevation error, got %s", stderr.String())
	}
}
