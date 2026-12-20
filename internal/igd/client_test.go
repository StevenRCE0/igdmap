package igd_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"igdmap/internal/igd"
	"igdmap/internal/mockigd"
	"igdmap/internal/netiface"
)

func TestClientAgainstMockIGD(t *testing.T) {
	srv := mockigd.Start()
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	httpClient := igd.NewHTTPClient(5 * time.Second)
	gw, err := igd.FetchGateway(ctx, srv.Location(), httpClient)
	if err != nil {
		t.Fatal(err)
	}
	if gw.FriendlyName != "Mock IGD" {
		t.Fatalf("name %q", gw.FriendlyName)
	}
	client := igd.NewClient(gw, httpClient)

	ip, err := client.ExternalIP(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ip != "203.0.113.10" {
		t.Fatalf("external ip %q", ip)
	}

	err = client.AddPortMapping(ctx, igd.PortMapping{
		InternalIP:   "192.168.1.10",
		InternalPort: 8080,
		ExternalPort: 8080,
		Protocol:     "TCP",
		Description:  "web",
		Lease:        0,
	})
	if err != nil {
		t.Fatal(err)
	}

	entries, err := client.ListPortMappings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].InternalClient != "192.168.1.10" || entries[0].ExternalPort != 8080 {
		t.Fatalf("list %+v", entries)
	}

	specific, err := client.GetSpecificPortMapping(ctx, 8080, "TCP")
	if err != nil {
		t.Fatal(err)
	}
	if specific.Description != "web" {
		t.Fatalf("specific %+v", specific)
	}

	if err := client.DeletePortMapping(ctx, 8080, "TCP"); err != nil {
		t.Fatal(err)
	}
	if err := client.DeletePortMapping(ctx, 8080, "TCP"); err != nil {
		t.Fatalf("idempotent delete: %v", err)
	}
	entries, err = client.ListPortMappings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected empty list, got %+v", entries)
	}
}

func TestAddConflict(t *testing.T) {
	srv := mockigd.Start()
	defer srv.Close()
	ctx := context.Background()
	httpClient := igd.NewHTTPClient(5 * time.Second)
	gw, err := igd.FetchGateway(ctx, srv.Location(), httpClient)
	if err != nil {
		t.Fatal(err)
	}
	client := igd.NewClient(gw, httpClient)

	first := igd.PortMapping{InternalIP: "192.168.1.10", InternalPort: 80, ExternalPort: 80, Protocol: "TCP", Description: "a"}
	if err := client.AddPortMapping(ctx, first); err != nil {
		t.Fatal(err)
	}
	// Same mapping is treated as success.
	if err := client.AddPortMapping(ctx, first); err != nil {
		t.Fatal(err)
	}
	conflict := first
	conflict.InternalIP = "192.168.1.11"
	if err := client.AddPortMapping(ctx, conflict); err == nil {
		t.Fatal("expected conflict")
	}
}

func TestReplacePortMappingUpdatesInternalClient(t *testing.T) {
	srv := mockigd.Start()
	defer srv.Close()
	ctx := context.Background()
	httpClient := igd.NewHTTPClient(5 * time.Second)
	gw, err := igd.FetchGateway(ctx, srv.Location(), httpClient)
	if err != nil {
		t.Fatal(err)
	}
	client := igd.NewClient(gw, httpClient)

	first := igd.PortMapping{InternalIP: "192.168.1.10", InternalPort: 80, ExternalPort: 80, Protocol: "TCP", Description: "a"}
	if err := client.AddPortMapping(ctx, first); err != nil {
		t.Fatal(err)
	}
	updated := first
	updated.InternalIP = "192.168.1.11"
	if err := client.ReplacePortMapping(ctx, updated); err != nil {
		t.Fatal(err)
	}
	entries, err := client.ListPortMappings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].InternalClient != "192.168.1.11" {
		t.Fatalf("replaced mapping %+v", entries)
	}
}

func TestPinnedHTTPClientUsesLoopbackInterface(t *testing.T) {
	srv := mockigd.Start()
	defer srv.Close()

	iface, err := netiface.Resolve("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	httpClient, _, err := igd.NewPinnedHTTPClient(5*time.Second, "127.0.0.1", iface[0])
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := igd.FetchGateway(ctx, srv.Location(), httpClient); err != nil {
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

func TestBoundHTTPClientUsesLocalAddress(t *testing.T) {
	srv := mockigd.Start()
	defer srv.Close()

	httpClient, err := igd.NewBoundHTTPClient(5*time.Second, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := igd.FetchGateway(ctx, srv.Location(), httpClient); err != nil {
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

func TestBoundHTTPClientRejectsUnavailableAddress(t *testing.T) {
	_, err := igd.NewBoundHTTPClient(time.Second, "203.0.113.1")
	if err == nil {
		t.Fatal("expected bind error")
	}
	if !strings.Contains(err.Error(), "could not bind HTTP connection to local address") {
		t.Fatalf("error %v", err)
	}
}

func TestBoundHTTPClientIgnoresEnvironmentProxy(t *testing.T) {
	srv := mockigd.Start()
	defer srv.Close()

	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("http_proxy", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("https_proxy", "http://127.0.0.1:1")

	httpClient, err := igd.NewBoundHTTPClient(5*time.Second, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := igd.FetchGateway(ctx, srv.Location(), httpClient); err != nil {
		t.Fatalf("LAN request used environment proxy: %v", err)
	}
}

func TestFetchGatewayMissing(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err := igd.FetchGateway(ctx, "http://127.0.0.1:1/rootDesc.xml", igd.NewHTTPClient(time.Second))
	if err == nil {
		t.Fatal("expected error")
	}
}
