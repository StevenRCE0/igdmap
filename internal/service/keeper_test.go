package service_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"igdmap/internal/config"
	"igdmap/internal/mockigd"
	"igdmap/internal/service"
)

func TestKeeperApplyRenewAndRemove(t *testing.T) {
	srv := mockigd.Start()
	defer srv.Close()

	dir := t.TempDir()
	cfg := filepath.Join(dir, "igdmap.toml")
	content := "[[mapping]]\nip = \"192.168.1.10\"\nport = 8080\nprotocol = \"TCP\"\nlease = 30\ndescription = \"web\"\n"
	if err := os.WriteFile(cfg, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	var log bytes.Buffer
	keeper := &service.Keeper{
		ConfigPath: cfg,
		Interface:  "127.0.0.1",
		Location:   srv.Location(),
		Refresh:    10 * time.Second,
		Log:        &log,
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- keeper.Run(ctx)
	}()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if len(srv.Mappings()) == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(srv.Mappings()) != 1 {
		cancel()
		t.Fatalf("mapping was not applied: %s", log.String())
	}
	if srv.Mappings()[0].Lease != 30 {
		t.Fatalf("lease %d", srv.Mappings()[0].Lease)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("keeper did not stop")
	}
	if len(srv.Mappings()) != 0 {
		t.Fatalf("mappings were not removed on stop: %+v", srv.Mappings())
	}
}

func TestKeeperOmittedIPUsesInterfaceAddress(t *testing.T) {
	srv := mockigd.Start()
	defer srv.Close()

	dir := t.TempDir()
	cfg := filepath.Join(dir, "igdmap.toml")
	if err := os.WriteFile(cfg, []byte("[[mapping]]\nport = 8080\nprotocol = \"TCP\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	keeper := &service.Keeper{
		ConfigPath: cfg,
		Interface:  "127.0.0.1",
		Location:   srv.Location(),
		Refresh:    10 * time.Second,
	}
	if err := keeper.ApplyOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(srv.Mappings()) != 1 || srv.Mappings()[0].InternalClient != "127.0.0.1" {
		t.Fatalf("mappings %+v", srv.Mappings())
	}
}

func TestKeeperReplacesMappingWhenLocalIPChanges(t *testing.T) {
	srv := mockigd.Start()
	defer srv.Close()

	dir := t.TempDir()
	cfg := filepath.Join(dir, "igdmap.toml")
	if err := os.WriteFile(cfg, []byte("[[mapping]]\nport = 8080\nprotocol = \"TCP\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	localIP := "192.168.1.10"
	keeper := &service.Keeper{
		ConfigPath: cfg,
		Interface:  "127.0.0.1",
		Location:   srv.Location(),
		Refresh:    10 * time.Second,
		LookupLocalIP: func() (string, error) {
			return localIP, nil
		},
	}
	if err := keeper.ApplyOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(srv.Mappings()) != 1 || srv.Mappings()[0].InternalClient != "192.168.1.10" {
		t.Fatalf("initial mappings %+v", srv.Mappings())
	}

	localIP = "192.168.1.20"
	if err := keeper.ApplyOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(srv.Mappings()) != 1 || srv.Mappings()[0].InternalClient != "192.168.1.20" {
		t.Fatalf("updated mappings %+v", srv.Mappings())
	}
}

func TestKeeperOmittedIPFailsWhenLookupFails(t *testing.T) {
	srv := mockigd.Start()
	defer srv.Close()

	dir := t.TempDir()
	cfg := filepath.Join(dir, "igdmap.toml")
	if err := os.WriteFile(cfg, []byte("[[mapping]]\nport = 8080\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	keeper := &service.Keeper{
		ConfigPath: cfg,
		Interface:  "127.0.0.1",
		Location:   srv.Location(),
		LookupLocalIP: func() (string, error) {
			return "", os.ErrNotExist
		},
	}
	err := keeper.ApplyOnce(context.Background())
	if err == nil {
		t.Fatal("expected lookup failure")
	}
}

func TestKeeperHTTPUsesInterfaceAddress(t *testing.T) {
	srv := mockigd.Start()
	defer srv.Close()

	dir := t.TempDir()
	cfg := filepath.Join(dir, "igdmap.toml")
	if err := os.WriteFile(cfg, []byte("[[mapping]]\nip = \"192.168.1.10\"\nport = 8080\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	keeper := &service.Keeper{
		ConfigPath: cfg,
		Interface:  "127.0.0.1",
		Location:   srv.Location(),
	}
	if err := keeper.ApplyOnce(context.Background()); err != nil {
		t.Fatal(err)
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

func TestRefreshForMappings(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "igdmap.toml")
	if err := os.WriteFile(cfg, []byte("[[mapping]]\nip = \"192.168.1.10\"\nport = 9\nlease = 20\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mappings, err := config.Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got := service.RefreshForMappings(mappings, 60*time.Second)
	if got != 10*time.Second {
		t.Fatalf("refresh %s, want 10s floor for a 20s lease", got)
	}
}

func TestKeeperFromArgs(t *testing.T) {
	k, err := service.KeeperFromArgs([]string{"service", "run", "--config", "/tmp/igdmap.toml", "--interface", "eth0", "--refresh", "30s"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if k.ConfigPath != "/tmp/igdmap.toml" || k.Interface != "eth0" || k.Refresh != 30*time.Second {
		t.Fatalf("keeper %+v", k)
	}
}
