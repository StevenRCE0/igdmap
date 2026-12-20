package igd

import (
	"encoding/xml"
	"fmt"
	"net/url"
	"strings"
)

// Gateway is a discovered IGD with a usable WAN connection control URL.
type Gateway struct {
	FriendlyName string
	Manufacturer string
	ModelName    string
	DeviceType   string
	Location     string
	ControlURL   string
	ServiceType  string
	LocalIP      string
	Interface    string
}

type xmlRoot struct {
	XMLName xml.Name  `xml:"root"`
	URLBase string    `xml:"URLBase"`
	Device  xmlDevice `xml:"device"`
}

type xmlDevice struct {
	DeviceType   string       `xml:"deviceType"`
	FriendlyName string       `xml:"friendlyName"`
	Manufacturer string       `xml:"manufacturer"`
	ModelName    string       `xml:"modelName"`
	DeviceList   []xmlDevice  `xml:"deviceList>device"`
	ServiceList  []xmlService `xml:"serviceList>service"`
}

type xmlService struct {
	ServiceType string `xml:"serviceType"`
	ServiceID   string `xml:"serviceId"`
	ControlURL  string `xml:"controlURL"`
	SCPDURL     string `xml:"SCPDURL"`
	EventSubURL string `xml:"eventSubURL"`
}

type foundService struct {
	service xmlService
	device  xmlDevice
}

// ParseDeviceDescription extracts the preferred WAN connection service from an IGD description.
func ParseDeviceDescription(location string, body []byte) (*Gateway, error) {
	var root xmlRoot
	if err := xml.Unmarshal(body, &root); err != nil {
		return nil, fmt.Errorf("parse device description from %s: %w", location, err)
	}

	services := collectServices(root.Device)
	chosen, ok := pickWANService(services)
	if !ok {
		return nil, fmt.Errorf("%w: %s has no WANIPConnection or WANPPPConnection service", ErrNotIGD, location)
	}

	base := strings.TrimSpace(root.URLBase)
	if base == "" {
		base = location
	}
	control, err := resolveURL(base, chosen.service.ControlURL)
	if err != nil {
		return nil, fmt.Errorf("resolve control URL %q: %w", chosen.service.ControlURL, err)
	}

	name := strings.TrimSpace(root.Device.FriendlyName)
	if name == "" {
		name = strings.TrimSpace(chosen.device.FriendlyName)
	}

	return &Gateway{
		FriendlyName: name,
		Manufacturer: strings.TrimSpace(root.Device.Manufacturer),
		ModelName:    strings.TrimSpace(root.Device.ModelName),
		DeviceType:   strings.TrimSpace(root.Device.DeviceType),
		Location:     location,
		ControlURL:   control,
		ServiceType:  strings.TrimSpace(chosen.service.ServiceType),
	}, nil
}

func collectServices(dev xmlDevice) []foundService {
	var out []foundService
	for _, svc := range dev.ServiceList {
		out = append(out, foundService{service: svc, device: dev})
	}
	for _, child := range dev.DeviceList {
		out = append(out, collectServices(child)...)
	}
	return out
}

func pickWANService(services []foundService) (foundService, bool) {
	rank := func(st string) int {
		s := strings.ToLower(st)
		switch {
		case strings.Contains(s, "wanipconnection:2"):
			return 1
		case strings.Contains(s, "wanipconnection:1"):
			return 2
		case strings.Contains(s, "wanipconnection"):
			return 3
		case strings.Contains(s, "wanpppconnection:1"):
			return 4
		case strings.Contains(s, "wanpppconnection"):
			return 5
		default:
			return 100
		}
	}
	bestRank := 100
	var best foundService
	found := false
	for _, svc := range services {
		r := rank(svc.service.ServiceType)
		if r < bestRank && strings.TrimSpace(svc.service.ControlURL) != "" {
			bestRank = r
			best = svc
			found = true
		}
	}
	return best, found
}

func resolveURL(base, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", fmt.Errorf("empty URL")
	}
	refURL, err := url.Parse(ref)
	if err != nil {
		return "", err
	}
	if refURL.IsAbs() {
		return refURL.String(), nil
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	return baseURL.ResolveReference(refURL).String(), nil
}
