package plex

import (
	"context"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"syscall"
	"testing"
)

func TestReachReason(t *testing.T) {
	cases := map[string]error{
		ReachDNS:          fmt.Errorf("%w: %w", ErrUnreachable, &net.DNSError{Err: "no such host", Name: "x.plex.direct"}),
		ReachRefused:      fmt.Errorf("%w: %w", ErrUnreachable, &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}),
		ReachTLS:          fmt.Errorf("%w: %w", ErrUnreachable, x509.UnknownAuthorityError{}),
		ReachClosed:       fmt.Errorf("%w: %w", ErrUnreachable, io.EOF),
		ReachUnauthorized: ErrUnauthorized,
		ReachOther:        fmt.Errorf("something else"),
	}
	for want, err := range cases {
		if got := ReachReason(err); got != want {
			t.Errorf("ReachReason(%v) = %q, want %q", err, got, want)
		}
	}
	if got := ReachReason(fmt.Errorf("%w: %w", ErrUnreachable, &net.OpError{Op: "dial", Err: timeoutErr{}})); got != ReachTimeout {
		t.Errorf("timeout gave %q", got)
	}
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

// Another web app at the typed address (the NAS's own page when the port
// :32400 is missing) answered: that is not "the server doesn't answer".
func TestReachReason_AnotherWebAppAnswers(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"html page": func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "<!DOCTYPE html><html>NAS</html>") },
		"empty 200": func(w http.ResponseWriter, _ *http.Request) {},
		"404":       http.NotFound,
		"405":       func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusMethodNotAllowed) },
	} {
		srv := httptest.NewServer(h)
		_, err := NewHTTPClient("test").Identity(context.Background(), Conn{URL: srv.URL})
		srv.Close()
		if got := ReachReason(err); got != ReachNotPlex {
			t.Errorf("%s: ReachReason(%v) = %q, want %q", name, err, got, ReachNotPlex)
		}
	}
}
