package igd

import (
	"errors"
	"fmt"
)

// Exit-oriented sentinel errors used by the CLI.
var (
	ErrNoGateway    = errors.New("no UPnP Internet Gateway Device found")
	ErrUPnPDisabled = errors.New("UPnP appears to be disabled on the gateway")
	ErrNotIGD       = errors.New("discovered device is not an Internet Gateway Device")
)

// Fault is a UPnP SOAP fault returned by the gateway.
type Fault struct {
	Action      string
	HTTPStatus  int
	Code        int
	Description string
	Body        string
}

func (f *Fault) Error() string {
	if f.Code != 0 && f.Description != "" {
		return fmt.Sprintf("%s failed: UPnP error %d (%s)", f.Action, f.Code, f.Description)
	}
	if f.Code != 0 {
		return fmt.Sprintf("%s failed: UPnP error %d", f.Action, f.Code)
	}
	if f.HTTPStatus != 0 {
		return fmt.Sprintf("%s failed: HTTP %d", f.Action, f.HTTPStatus)
	}
	return fmt.Sprintf("%s failed", f.Action)
}

// Common IGD error codes.
const (
	ErrCodeInvalidArgs                  = 402
	ErrCodeActionFailed                 = 501
	ErrCodeActionNotAuthorized          = 606
	ErrCodeSpecifiedArrayIndexInvalid   = 713
	ErrCodeNoSuchEntryInArray           = 714
	ErrCodeConflictInMappingEntry       = 718
	ErrCodeSamePortValuesRequired       = 724
	ErrCodeOnlyPermanentLeases          = 725
	ErrCodeRemoteHostOnlySupportsWild   = 726
	ErrCodeExternalPortOnlySupportsWild = 727
)

// IsFaultCode reports whether err is a SOAP fault with the given UPnP code.
func IsFaultCode(err error, code int) bool {
	var fault *Fault
	return errors.As(err, &fault) && fault.Code == code
}
