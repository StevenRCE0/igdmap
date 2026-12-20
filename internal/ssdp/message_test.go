package ssdp

import (
	"strings"
	"testing"
)

func TestBuildMSearch(t *testing.T) {
	msg := string(BuildMSearch("urn:schemas-upnp-org:device:InternetGatewayDevice:1", 2))
	for _, want := range []string{
		"M-SEARCH * HTTP/1.1\r\n",
		"HOST: 239.255.255.250:1900\r\n",
		"MAN: \"ssdp:discover\"\r\n",
		"MX: 2\r\n",
		"ST: urn:schemas-upnp-org:device:InternetGatewayDevice:1\r\n",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("M-SEARCH missing %q in %q", want, msg)
		}
	}
	if !strings.HasSuffix(msg, "\r\n\r\n") {
		t.Fatal("M-SEARCH must end with blank line")
	}
}

func TestParseResponse(t *testing.T) {
	raw := "HTTP/1.1 200 OK\r\n" +
		"CACHE-CONTROL: max-age=120\r\n" +
		"LOCATION: http://192.168.1.1:5000/rootDesc.xml\r\n" +
		"ST: urn:schemas-upnp-org:device:InternetGatewayDevice:1\r\n" +
		"USN: uuid:abc::urn:schemas-upnp-org:device:InternetGatewayDevice:1\r\n" +
		"SERVER: Router/1.0 UPnP/1.1 IGD/1.0\r\n" +
		"\r\n"
	resp, err := ParseResponse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Location != "http://192.168.1.1:5000/rootDesc.xml" {
		t.Fatalf("location %q", resp.Location)
	}
	if resp.ST != "urn:schemas-upnp-org:device:InternetGatewayDevice:1" {
		t.Fatalf("st %q", resp.ST)
	}
	if !resp.IsDiscoverReply() {
		t.Fatal("expected discover reply")
	}
}

func TestParseResponseCaseInsensitiveHeaders(t *testing.T) {
	raw := "HTTP/1.1 200 OK\nlocation: http://10.0.0.1/desc.xml\nst: upnp:rootdevice\n\n"
	resp, err := ParseResponse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Location != "http://10.0.0.1/desc.xml" {
		t.Fatalf("location %q", resp.Location)
	}
}

func TestParseResponseRejectsGarbage(t *testing.T) {
	if _, err := ParseResponse([]byte("")); err == nil {
		t.Fatal("expected error for empty datagram")
	}
	if _, err := ParseResponse([]byte("not-ssdp")); err == nil {
		t.Fatal("expected error for garbage")
	}
}

func TestParseMSearch(t *testing.T) {
	msg := BuildMSearch("ssdp:all", 3)
	st, mx, err := ParseMSearch(msg)
	if err != nil {
		t.Fatal(err)
	}
	if st != "ssdp:all" || mx != 3 {
		t.Fatalf("st=%q mx=%d", st, mx)
	}
}

func TestBuildAndParseRoundTrip(t *testing.T) {
	raw := BuildResponse("http://127.0.0.1:1234/rootDesc.xml", "urn:schemas-upnp-org:device:InternetGatewayDevice:1", "", "")
	resp, err := ParseResponse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Location != "http://127.0.0.1:1234/rootDesc.xml" {
		t.Fatalf("location %q", resp.Location)
	}
	if !resp.IsDiscoverReply() {
		t.Fatal("expected discover reply")
	}
}

func TestNotifyAliveIsDiscoverReply(t *testing.T) {
	raw := "NOTIFY * HTTP/1.1\r\n" +
		"HOST: 239.255.255.250:1900\r\n" +
		"LOCATION: http://192.168.1.1/desc.xml\r\n" +
		"NT: urn:schemas-upnp-org:device:InternetGatewayDevice:1\r\n" +
		"NTS: ssdp:alive\r\n" +
		"\r\n"
	resp, err := ParseResponse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !resp.IsDiscoverReply() {
		t.Fatal("alive notify should be usable")
	}
}
