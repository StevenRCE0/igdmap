package igd

import (
	"strings"
	"testing"
)

func TestBuildSOAPRequest(t *testing.T) {
	body := string(BuildSOAPRequest(
		"urn:schemas-upnp-org:service:WANIPConnection:1",
		"AddPortMapping",
		[][2]string{
			{"NewRemoteHost", ""},
			{"NewExternalPort", "8080"},
			{"NewProtocol", "TCP"},
			{"NewInternalPort", "8080"},
			{"NewInternalClient", "192.168.1.10"},
			{"NewEnabled", "1"},
			{"NewPortMappingDescription", "web & ui"},
			{"NewLeaseDuration", "0"},
		},
	))
	for _, want := range []string{
		`<u:AddPortMapping xmlns:u="urn:schemas-upnp-org:service:WANIPConnection:1">`,
		"<NewExternalPort>8080</NewExternalPort>",
		"<NewInternalClient>192.168.1.10</NewInternalClient>",
		"<NewPortMappingDescription>web &amp; ui</NewPortMappingDescription>",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("SOAP body missing %q in %s", want, body)
		}
	}
	got := SOAPActionHeader("urn:schemas-upnp-org:service:WANIPConnection:1", "AddPortMapping")
	want := `"urn:schemas-upnp-org:service:WANIPConnection:1#AddPortMapping"`
	if got != want {
		t.Fatalf("SOAPAction %q", got)
	}
}

func TestParseExternalIP(t *testing.T) {
	body := []byte(`<?xml version="1.0"?>
<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/">
  <s:Body>
    <u:GetExternalIPAddressResponse xmlns:u="urn:schemas-upnp-org:service:WANIPConnection:1">
      <NewExternalIPAddress>203.0.113.10</NewExternalIPAddress>
    </u:GetExternalIPAddressResponse>
  </s:Body>
</s:Envelope>`)
	ip, err := ParseExternalIP(body)
	if err != nil {
		t.Fatal(err)
	}
	if ip != "203.0.113.10" {
		t.Fatalf("ip %q", ip)
	}
}

func TestParseSOAPFault(t *testing.T) {
	body := []byte(`<?xml version="1.0"?>
<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/">
  <s:Body>
    <s:Fault>
      <faultcode>s:Client</faultcode>
      <faultstring>UPnPError</faultstring>
      <detail>
        <UPnPError xmlns="urn:schemas-upnp-org:control-1-0">
          <errorCode>718</errorCode>
          <errorDescription>ConflictInMappingEntry</errorDescription>
        </UPnPError>
      </detail>
    </s:Fault>
  </s:Body>
</s:Envelope>`)
	fault := ParseSOAPFault("AddPortMapping", 500, body)
	if fault == nil {
		t.Fatal("expected fault")
	}
	if fault.Code != 718 || fault.Description != "ConflictInMappingEntry" {
		t.Fatalf("fault %+v", fault)
	}
	if !strings.Contains(fault.Error(), "718") {
		t.Fatalf("error text %q", fault.Error())
	}
}

func TestParsePortMappingEntry(t *testing.T) {
	body := []byte(`<?xml version="1.0"?>
<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/">
  <s:Body>
    <u:GetGenericPortMappingEntryResponse xmlns:u="urn:schemas-upnp-org:service:WANIPConnection:1">
      <NewRemoteHost></NewRemoteHost>
      <NewExternalPort>8080</NewExternalPort>
      <NewProtocol>TCP</NewProtocol>
      <NewInternalPort>8080</NewInternalPort>
      <NewInternalClient>192.168.1.10</NewInternalClient>
      <NewEnabled>1</NewEnabled>
      <NewPortMappingDescription>web</NewPortMappingDescription>
      <NewLeaseDuration>0</NewLeaseDuration>
    </u:GetGenericPortMappingEntryResponse>
  </s:Body>
</s:Envelope>`)
	entry, err := ParsePortMappingEntry("GetGenericPortMappingEntry", body)
	if err != nil {
		t.Fatal(err)
	}
	if entry.ExternalPort != 8080 || entry.InternalClient != "192.168.1.10" || entry.Protocol != "TCP" {
		t.Fatalf("entry %+v", entry)
	}
	if !entry.Enabled || entry.Description != "web" {
		t.Fatalf("entry %+v", entry)
	}
}

func TestParseDeviceDescription(t *testing.T) {
	body := []byte(`<?xml version="1.0"?>
<root xmlns="urn:schemas-upnp-org:device-1-0">
  <URLBase>http://192.168.1.1:5000/</URLBase>
  <device>
    <deviceType>urn:schemas-upnp-org:device:InternetGatewayDevice:1</deviceType>
    <friendlyName>Test Gateway</friendlyName>
    <manufacturer>Example</manufacturer>
    <modelName>X1</modelName>
    <deviceList>
      <device>
        <deviceType>urn:schemas-upnp-org:device:WANDevice:1</deviceType>
        <friendlyName>WANDevice</friendlyName>
        <deviceList>
          <device>
            <deviceType>urn:schemas-upnp-org:device:WANConnectionDevice:1</deviceType>
            <friendlyName>WANConnectionDevice</friendlyName>
            <serviceList>
              <service>
                <serviceType>urn:schemas-upnp-org:service:WANPPPConnection:1</serviceType>
                <controlURL>/ctl/PPP</controlURL>
              </service>
              <service>
                <serviceType>urn:schemas-upnp-org:service:WANIPConnection:1</serviceType>
                <controlURL>/ctl/IPConn</controlURL>
              </service>
            </serviceList>
          </device>
        </deviceList>
      </device>
    </deviceList>
  </device>
</root>`)
	gw, err := ParseDeviceDescription("http://192.168.1.1:5000/rootDesc.xml", body)
	if err != nil {
		t.Fatal(err)
	}
	if gw.FriendlyName != "Test Gateway" {
		t.Fatalf("name %q", gw.FriendlyName)
	}
	if gw.ServiceType != "urn:schemas-upnp-org:service:WANIPConnection:1" {
		t.Fatalf("service %q", gw.ServiceType)
	}
	if gw.ControlURL != "http://192.168.1.1:5000/ctl/IPConn" {
		t.Fatalf("control %q", gw.ControlURL)
	}
}

func TestParseDeviceDescriptionRejectsNonIGD(t *testing.T) {
	body := []byte(`<?xml version="1.0"?>
<root>
  <device>
    <deviceType>urn:schemas-upnp-org:device:MediaServer:1</deviceType>
    <friendlyName>NAS</friendlyName>
  </device>
</root>`)
	_, err := ParseDeviceDescription("http://192.168.1.2/desc.xml", body)
	if err == nil {
		t.Fatal("expected error")
	}
}
