// Package weburl is the one rule for an address a phone is sent to: the QR code of the TV's
// phone dialog (qr.png?text=) and the setting tv.home.phoneUrl both use it, so a value that
// one accepts is a value the other draws.
package weburl

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// MaxBytes is the longest address accepted. The unit is bytes of the UTF-8 text, not characters.
const MaxBytes = 200

// Reasons, stable strings for tests and messages.
var (
	ErrScheme   = errors.New("the address must start with http:// or https://")
	ErrHost     = errors.New("the address needs a host name or IP address")
	ErrPort     = errors.New("the port must be a number from 1 to 65535")
	ErrLocal    = errors.New("a phone cannot reach this address (localhost, loopback or 0.0.0.0)")
	ErrLength   = errors.New("the address is longer than 200 bytes")
	ErrUserinfo = errors.New("the address must not contain a user name or password")
	ErrNumeric  = errors.New("a numeric host must be a complete IPv4 address such as 192.168.1.10")
)

// Parse checks s and returns it ready to encode: trimmed, with the scheme in lower case. Path, query and
// fragment of a valid address (a reverse proxy's sub-path) stay exactly as written.
func Parse(s string) (string, error) {
	s = strings.TrimSpace(s)
	if len(s) > MaxBytes {
		return "", ErrLength
	}
	i := strings.Index(s, "://")
	if i < 0 {
		return "", ErrScheme
	}
	scheme := strings.ToLower(s[:i])
	if scheme != "http" && scheme != "https" {
		return "", ErrScheme
	}
	s = scheme + s[i:]
	u, err := url.Parse(s)
	if err != nil {
		return "", ErrHost
	}
	if u.User != nil {
		return "", ErrUserinfo
	}
	host := u.Hostname()
	if host == "" {
		return "", ErrHost
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", ErrPort
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return "", ErrPort // "host:" with an empty port
	}
	if numericHost(host) {
		ip := net.ParseIP(host)
		if ip == nil || ip.To4() == nil || strings.Contains(host, ":") {
			return "", ErrNumeric
		}
	}
	if local(host) {
		return "", ErrLocal
	}
	return s, nil
}

// numericHost: a browser reads a host whose last label is a number (127.1, 2130706433, 0x7f.1, 192.168.1.999) as an IPv4
// address in some spelling, or refuses it. Only the complete dotted form (what net.ParseIP accepts: four decimal parts
// of 0 to 255, no leading zeros) is allowed for such a host; an IPv6 literal is not numeric in this sense.
func numericHost(host string) bool {
	if strings.Contains(host, ":") {
		return false
	}
	h := strings.TrimSuffix(host, ".")
	last := h[strings.LastIndex(h, ".")+1:]
	if last == "" {
		return false
	}
	if len(last) > 1 && (last[:2] == "0x" || last[:2] == "0X") {
		return true
	}
	for _, c := range last {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func local(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback() || ip.IsUnspecified()
	}
	return false
}
