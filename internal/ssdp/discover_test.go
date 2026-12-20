package ssdp_test

import (
	"bytes"
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"igdmap/internal/mockigd"
	"igdmap/internal/netiface"
	"igdmap/internal/ssdp"
)

func TestDiscoverAgainstMockResponder(t *testing.T) {
	igd := mockigd.Start()
	defer igd.Close()

	responder, err := mockigd.StartSSDP(igd.Location())
	if err != nil {
		t.Fatal(err)
	}
	defer responder.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var verbose bytes.Buffer
	found, err := ssdp.Discover(ctx, ssdp.Options{
		Interfaces: []netiface.Interface{{
			Name: "lo",
			IP:   net.IPv4(127, 0, 0, 1),
		}},
		Timeout:    800 * time.Millisecond,
		SearchAddr: responder.Addr(),
		Verbose:    &verbose,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) == 0 {
		t.Fatal("expected at least one discovery reply")
	}
	if found[0].Location != igd.Location() {
		t.Fatalf("location %q want %q", found[0].Location, igd.Location())
	}
	if !strings.Contains(verbose.String(), "ssdp: pinned to interface") {
		t.Fatalf("verbose output missing pin line: %s", verbose.String())
	}
}

func TestDiscoverTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := ssdp.Discover(ctx, ssdp.Options{
		Interfaces: []netiface.Interface{{
			Name: "lo",
			IP:   net.IPv4(127, 0, 0, 1),
		}},
		Timeout:    200 * time.Millisecond,
		SearchAddr: "127.0.0.1:9",
	})
	if err == nil {
		t.Fatal("expected timeout error")
	}
}
