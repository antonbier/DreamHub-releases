package plex

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"strings"
	"syscall"
)

// Reasons ReachReason names for a server that does not answer at an address.
const (
	ReachDNS          = "dns"          // the name does not resolve (a router's DNS-rebind protection blocks plex.direct names)
	ReachRefused      = "refused"      // nothing listens at that address and port
	ReachTimeout      = "timeout"      // no answer in time: another network, a firewall, the server is off
	ReachTLS          = "tls"          // the certificate is not trusted here or does not fit the name
	ReachClosed       = "closed"       // the server hung up: typically "Secure connections: Required" against a plain http address
	ReachUnauthorized = "unauthorized" // the server answered and refused the token
	ReachNotPlex      = "not_plex"     // something else answered there (another web app; often the port :32400 is missing)
	ReachOther        = "other"
)

// ReachReason sorts the error of a failed contact into what a person can act
// on, so the page can say "the name does not resolve, use the IP address"
// instead of "the server does not answer".
func ReachReason(err error) string {
	var dns *net.DNSError
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var invalid x509.CertificateInvalidError
	var rec tls.RecordHeaderError
	var ne net.Error
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrUnauthorized):
		return ReachUnauthorized
	case errors.Is(err, ErrNotPlexAnswer), errors.Is(err, ErrNotFound):
		// Something answered, but not Plex (every Plex server has /identity).
		// Before the transport cases: an empty body is io.EOF too.
		return ReachNotPlex
	case errors.As(err, &dns):
		return ReachDNS
	case errors.As(err, &unknown), errors.As(err, &host), errors.As(err, &invalid), errors.As(err, &rec):
		return ReachTLS
	case errors.Is(err, syscall.ECONNREFUSED):
		return ReachRefused
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return ReachTimeout
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET),
		strings.Contains(err.Error(), "malformed HTTP response"), strings.Contains(err.Error(), "server gave HTTP response to HTTPS client"):
		return ReachClosed
	}
	return ReachOther
}
