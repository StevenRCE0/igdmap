package igd

import (
	"fmt"
	"strconv"
	"strings"
)

const soapEnvelopeNS = "http://schemas.xmlsoap.org/soap/envelope/"
const soapEncodingNS = "http://schemas.xmlsoap.org/soap/encoding/"

// BuildSOAPRequest returns a SOAP 1.1 envelope for an IGD action.
func BuildSOAPRequest(serviceType, action string, args [][2]string) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?>`)
	b.WriteString("\n")
	b.WriteString(`<s:Envelope xmlns:s="`)
	b.WriteString(soapEnvelopeNS)
	b.WriteString(`" s:encodingStyle="`)
	b.WriteString(soapEncodingNS)
	b.WriteString(`">`)
	b.WriteString("<s:Body>")
	b.WriteString(`<u:`)
	b.WriteString(action)
	b.WriteString(` xmlns:u="`)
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
	b.WriteString(">")
	b.WriteString("</s:Body></s:Envelope>")
	return []byte(b.String())
}

// SOAPActionHeader returns the SOAPAction HTTP header value.
func SOAPActionHeader(serviceType, action string) string {
	return `"` + serviceType + "#" + action + `"`
}

// ParseSOAPFault extracts a UPnPError from a SOAP body, if present.
func ParseSOAPFault(action string, httpStatus int, body []byte) *Fault {
	fields := xmlLocalTexts(body)
	codeStr := firstText(fields, "errorCode", "ErrorCode")
	desc := firstText(fields, "errorDescription", "ErrorDescription")
	faultString := firstText(fields, "faultstring", "FaultString")
	if codeStr == "" && desc == "" && !strings.Contains(strings.ToLower(string(body)), "fault") {
		if httpStatus >= 400 {
			return &Fault{Action: action, HTTPStatus: httpStatus, Description: strings.TrimSpace(string(body)), Body: string(body)}
		}
		return nil
	}
	code := 0
	if codeStr != "" {
		if n, err := strconv.Atoi(codeStr); err == nil {
			code = n
		}
	}
	if desc == "" {
		desc = faultString
	}
	if code == 0 && desc == "" && httpStatus < 400 {
		return nil
	}
	return &Fault{
		Action:      action,
		HTTPStatus:  httpStatus,
		Code:        code,
		Description: desc,
		Body:        string(body),
	}
}

// ParseExternalIP reads NewExternalIPAddress from a GetExternalIPAddress response.
func ParseExternalIP(body []byte) (string, error) {
	if fault := ParseSOAPFault("GetExternalIPAddress", 200, body); fault != nil && fault.Code != 0 {
		return "", fault
	}
	fields := xmlLocalTexts(body)
	ip := firstText(fields, "NewExternalIPAddress", "ExternalIPAddress")
	if ip == "" {
		return "", fmt.Errorf("GetExternalIPAddress response missing NewExternalIPAddress")
	}
	return ip, nil
}

// PortMappingEntry is one mapping reported by the gateway.
type PortMappingEntry struct {
	RemoteHost     string
	ExternalPort   int
	Protocol       string
	InternalPort   int
	InternalClient string
	Enabled        bool
	Description    string
	LeaseDuration  int
}

// ParsePortMappingEntry reads a GetGenericPortMappingEntry or GetSpecificPortMappingEntry body.
func ParsePortMappingEntry(action string, body []byte) (*PortMappingEntry, error) {
	if fault := ParseSOAPFault(action, 200, body); fault != nil && fault.Code != 0 {
		return nil, fault
	}
	fields := xmlLocalTexts(body)
	extStr := firstText(fields, "NewExternalPort", "ExternalPort")
	proto := firstText(fields, "NewProtocol", "Protocol")
	intStr := firstText(fields, "NewInternalPort", "InternalPort")
	client := firstText(fields, "NewInternalClient", "InternalClient")
	if extStr == "" && proto == "" && client == "" {
		return nil, fmt.Errorf("%s response missing mapping fields", action)
	}
	entry := &PortMappingEntry{
		RemoteHost:     firstText(fields, "NewRemoteHost", "RemoteHost"),
		Protocol:       strings.ToUpper(proto),
		InternalClient: client,
		Description:    firstText(fields, "NewPortMappingDescription", "PortMappingDescription"),
	}
	if extStr != "" {
		n, err := strconv.Atoi(extStr)
		if err != nil {
			return nil, fmt.Errorf("%s: invalid external port %q", action, extStr)
		}
		entry.ExternalPort = n
	}
	if intStr != "" {
		n, err := strconv.Atoi(intStr)
		if err != nil {
			return nil, fmt.Errorf("%s: invalid internal port %q", action, intStr)
		}
		entry.InternalPort = n
	}
	enabled := firstText(fields, "NewEnabled", "Enabled")
	entry.Enabled = enabled == "" || enabled == "1" || strings.EqualFold(enabled, "true") || strings.EqualFold(enabled, "yes")
	if lease := firstText(fields, "NewLeaseDuration", "LeaseDuration"); lease != "" {
		n, err := strconv.Atoi(lease)
		if err == nil {
			entry.LeaseDuration = n
		}
	}
	return entry, nil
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
