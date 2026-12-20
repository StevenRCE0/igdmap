// Package mockigd is an in-process UPnP IGD used by tests.
package mockigd

import (
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"

	"igdmap/internal/igd"
	"igdmap/internal/ssdp"
)

const serviceType = "urn:schemas-upnp-org:service:WANIPConnection:1"

// Mapping is one stored port forward.
type Mapping struct {
	ExternalPort   int
	Protocol       string
	InternalPort   int
	InternalClient string
	Description    string
	Lease          int
	Enabled        bool
}

// Server is a mock Internet Gateway Device.
type Server struct {
	HTTP       *httptest.Server
	ExternalIP string

	mu       sync.Mutex
	mappings []Mapping
	sources  []string
}

// Start launches an HTTP IGD. Close the returned server when finished.
func Start() *Server {
	s := &Server{ExternalIP: "203.0.113.10"}
	mux := http.NewServeMux()
	mux.HandleFunc("/rootDesc.xml", s.handleDesc)
	mux.HandleFunc("/ctl/IPConn", s.handleSOAP)
	mux.HandleFunc("/", s.handleDesc)
	s.HTTP = httptest.NewServer(mux)
	return s
}

// Location is the device description URL.
func (s *Server) Location() string {
	return s.HTTP.URL + "/rootDesc.xml"
}

// Close shuts down the HTTP server.
func (s *Server) Close() {
	s.HTTP.Close()
}

// Mappings returns a copy of current mappings.
func (s *Server) Mappings() []Mapping {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Mapping, len(s.mappings))
	copy(out, s.mappings)
	return out
}

// Sources returns the remote IPv4 addresses of HTTP connections received so far.
func (s *Server) Sources() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.sources))
	copy(out, s.sources)
	return out
}

func (s *Server) recordSource(r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	s.mu.Lock()
	s.sources = append(s.sources, host)
	s.mu.Unlock()
}

func (s *Server) handleDesc(w http.ResponseWriter, r *http.Request) {
	s.recordSource(r)
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	base := s.HTTP.URL + "/"
	body := fmt.Sprintf(`<?xml version="1.0"?>
<root xmlns="urn:schemas-upnp-org:device-1-0">
  <specVersion><major>1</major><minor>0</minor></specVersion>
  <URLBase>%s</URLBase>
  <device>
    <deviceType>urn:schemas-upnp-org:device:InternetGatewayDevice:1</deviceType>
    <friendlyName>Mock IGD</friendlyName>
    <manufacturer>igdmap</manufacturer>
    <modelName>mock</modelName>
    <UDN>uuid:mock-igd</UDN>
    <deviceList>
      <device>
        <deviceType>urn:schemas-upnp-org:device:WANDevice:1</deviceType>
        <friendlyName>WANDevice</friendlyName>
        <UDN>uuid:mock-wan</UDN>
        <deviceList>
          <device>
            <deviceType>urn:schemas-upnp-org:device:WANConnectionDevice:1</deviceType>
            <friendlyName>WANConnectionDevice</friendlyName>
            <UDN>uuid:mock-wanconn</UDN>
            <serviceList>
              <service>
                <serviceType>%s</serviceType>
                <serviceId>urn:upnp-org:serviceId:WANIPConn1</serviceId>
                <controlURL>/ctl/IPConn</controlURL>
                <eventSubURL>/evt/IPConn</eventSubURL>
                <SCPDURL>/WANIPCn.xml</SCPDURL>
              </service>
            </serviceList>
          </device>
        </deviceList>
      </device>
    </deviceList>
  </device>
</root>`, xmlEscape(base), serviceType)
	w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
	_, _ = io.WriteString(w, body)
}

func (s *Server) handleSOAP(w http.ResponseWriter, r *http.Request) {
	s.recordSource(r)
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	action := soapAction(r.Header.Get("SOAPAction"), body)
	fields := parseFields(body)

	var resp string
	var fault *igd.Fault
	switch action {
	case "GetExternalIPAddress":
		resp = soapOK(action, [][2]string{{"NewExternalIPAddress", s.ExternalIP}})
	case "AddPortMapping":
		fault = s.add(fields)
		if fault == nil {
			resp = soapOK(action, nil)
		}
	case "DeletePortMapping":
		fault = s.delete(fields)
		if fault == nil {
			resp = soapOK(action, nil)
		}
	case "GetGenericPortMappingEntry":
		resp, fault = s.generic(fields)
	case "GetSpecificPortMappingEntry":
		resp, fault = s.specific(fields)
	default:
		fault = &igd.Fault{Action: action, Code: 401, Description: "Invalid Action"}
	}

	w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
	if fault != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, soapFault(fault.Code, fault.Description))
		return
	}
	_, _ = io.WriteString(w, resp)
}

func (s *Server) add(fields map[string]string) *igd.Fault {
	ext, _ := strconv.Atoi(fields["NewExternalPort"])
	internal, _ := strconv.Atoi(fields["NewInternalPort"])
	proto := strings.ToUpper(fields["NewProtocol"])
	client := fields["NewInternalClient"]
	if ext < 1 || internal < 1 || (proto != "TCP" && proto != "UDP") || client == "" {
		return &igd.Fault{Action: "AddPortMapping", Code: 402, Description: "Invalid Args"}
	}
	lease, _ := strconv.Atoi(fields["NewLeaseDuration"])
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, m := range s.mappings {
		if m.ExternalPort == ext && m.Protocol == proto {
			if m.InternalClient != client {
				return &igd.Fault{Action: "AddPortMapping", Code: 718, Description: "ConflictInMappingEntry"}
			}
			s.mappings[i] = Mapping{
				ExternalPort:   ext,
				Protocol:       proto,
				InternalPort:   internal,
				InternalClient: client,
				Description:    fields["NewPortMappingDescription"],
				Lease:          lease,
				Enabled:        true,
			}
			return nil
		}
	}
	s.mappings = append(s.mappings, Mapping{
		ExternalPort:   ext,
		Protocol:       proto,
		InternalPort:   internal,
		InternalClient: client,
		Description:    fields["NewPortMappingDescription"],
		Lease:          lease,
		Enabled:        true,
	})
	return nil
}

func (s *Server) delete(fields map[string]string) *igd.Fault {
	ext, _ := strconv.Atoi(fields["NewExternalPort"])
	proto := strings.ToUpper(fields["NewProtocol"])
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, m := range s.mappings {
		if m.ExternalPort == ext && m.Protocol == proto {
			s.mappings = append(s.mappings[:i], s.mappings[i+1:]...)
			return nil
		}
	}
	return &igd.Fault{Action: "DeletePortMapping", Code: 714, Description: "NoSuchEntryInArray"}
}

func (s *Server) generic(fields map[string]string) (string, *igd.Fault) {
	idx, _ := strconv.Atoi(fields["NewPortMappingIndex"])
	s.mu.Lock()
	defer s.mu.Unlock()
	if idx < 0 || idx >= len(s.mappings) {
		return "", &igd.Fault{Action: "GetGenericPortMappingEntry", Code: 713, Description: "SpecifiedArrayIndexInvalid"}
	}
	return soapOK("GetGenericPortMappingEntry", mappingArgs(s.mappings[idx])), nil
}

func (s *Server) specific(fields map[string]string) (string, *igd.Fault) {
	ext, _ := strconv.Atoi(fields["NewExternalPort"])
	proto := strings.ToUpper(fields["NewProtocol"])
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.mappings {
		if m.ExternalPort == ext && m.Protocol == proto {
			return soapOK("GetSpecificPortMappingEntry", mappingArgs(m)), nil
		}
	}
	return "", &igd.Fault{Action: "GetSpecificPortMappingEntry", Code: 714, Description: "NoSuchEntryInArray"}
}

func mappingArgs(m Mapping) [][2]string {
	enabled := "0"
	if m.Enabled {
		enabled = "1"
	}
	return [][2]string{
		{"NewRemoteHost", ""},
		{"NewExternalPort", strconv.Itoa(m.ExternalPort)},
		{"NewProtocol", m.Protocol},
		{"NewInternalPort", strconv.Itoa(m.InternalPort)},
		{"NewInternalClient", m.InternalClient},
		{"NewEnabled", enabled},
		{"NewPortMappingDescription", m.Description},
		{"NewLeaseDuration", strconv.Itoa(m.Lease)},
	}
}

func soapOK(action string, args [][2]string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?>`)
	b.WriteString(`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">`)
	b.WriteString("<s:Body>")
	b.WriteString(`<u:`)
	b.WriteString(action)
	b.WriteString(`Response xmlns:u="`)
	b.WriteString(serviceType)
	b.WriteString(`">`)
	for _, arg := range args {
		b.WriteString("<")
		b.WriteString(arg[0])
		b.WriteString(">")
		b.WriteString(xmlEscape(arg[1]))
		b.WriteString("</")
		b.WriteString(arg[0])
		b.WriteString(">")
	}
	b.WriteString("</u:")
	b.WriteString(action)
	b.WriteString("Response></s:Body></s:Envelope>")
	return b.String()
}

func soapFault(code int, desc string) string {
	return fmt.Sprintf(`<?xml version="1.0"?>
<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">
  <s:Body>
    <s:Fault>
      <faultcode>s:Client</faultcode>
      <faultstring>UPnPError</faultstring>
      <detail>
        <UPnPError xmlns="urn:schemas-upnp-org:control-1-0">
          <errorCode>%d</errorCode>
          <errorDescription>%s</errorDescription>
        </UPnPError>
      </detail>
    </s:Fault>
  </s:Body>
</s:Envelope>`, code, xmlEscape(desc))
}

func soapAction(header string, body []byte) string {
	header = strings.Trim(header, `"`)
	if i := strings.LastIndex(header, "#"); i >= 0 && i+1 < len(header) {
		return header[i+1:]
	}
	fields := parseFields(body)
	_ = fields
	dec := xml.NewDecoder(strings.NewReader(string(body)))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		if start, ok := tok.(xml.StartElement); ok {
			switch start.Name.Local {
			case "Envelope", "Body", "Header":
				continue
			default:
				return start.Name.Local
			}
		}
	}
	return ""
}

func parseFields(body []byte) map[string]string {
	out := make(map[string]string)
	dec := xml.NewDecoder(strings.NewReader(string(body)))
	var stack []string
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			stack = append(stack, t.Name.Local)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) == 0 {
				continue
			}
			text := strings.TrimSpace(string(t))
			if text == "" {
				continue
			}
			key := stack[len(stack)-1]
			if _, exists := out[key]; !exists {
				out[key] = text
			}
		}
	}
	return out
}

func xmlEscape(s string) string {
	replacer := strings.NewReplacer(
		`&`, "&amp;",
		`<`, "&lt;",
		`>`, "&gt;",
		`"`, "&quot;",
		`'`, "&apos;",
	)
	return replacer.Replace(s)
}

// SSDPResponder answers M-SEARCH on a local UDP address.
type SSDPResponder struct {
	conn     *net.UDPConn
	Location string
	done     chan struct{}
}

// StartSSDP listens on 127.0.0.1:0 and replies with location.
func StartSSDP(location string) (*SSDPResponder, error) {
	addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		return nil, err
	}
	r := &SSDPResponder{conn: conn, Location: location, done: make(chan struct{})}
	go r.loop()
	return r, nil
}

// Addr is the host:port to send M-SEARCH datagrams to.
func (r *SSDPResponder) Addr() string {
	return r.conn.LocalAddr().String()
}

// Close stops the responder.
func (r *SSDPResponder) Close() {
	close(r.done)
	_ = r.conn.Close()
}

func (r *SSDPResponder) loop() {
	buf := make([]byte, 65535)
	for {
		n, src, err := r.conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-r.done:
				return
			default:
				return
			}
		}
		st, _, err := ssdp.ParseMSearch(buf[:n])
		if err != nil {
			continue
		}
		resp := ssdp.BuildResponse(r.Location, st, "uuid:mock-igd::"+st, "igdmap-mock/1.0 UPnP/1.1 mockigd/1.0")
		_, _ = r.conn.WriteToUDP(resp, src)
	}
}
