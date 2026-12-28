package extnet

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Limits (plan: "Request/response limits").
// sweepAbove is the size of the rate table above which idle keys are dropped.
const sweepAbove = 64

const (
	DefaultTimeout       = 5 * time.Second
	DefaultMaxBody       = 64 << 10
	DefaultRatePerMinute = 20
	DefaultConcurrent    = 4
	MaxRedirects         = 2
)

// Error codes.
const (
	CodeBadRequest   = "bad_request"
	CodeHostNotAllow = "host_not_allowed"
	CodeAddress      = "address_forbidden"
	CodeRedirect     = "redirect_refused"
	CodeTooLarge     = "too_large"
	CodeTimeout      = "timeout"
	CodeRateLimited  = "rate_limited"
	CodeBusy         = "busy"
	CodeUnreachable  = "unreachable"
)

// Error is what Do returns. Messages never contain header values, bodies or
// query strings (they may hold secrets).
type Error struct {
	Code       string
	Message    string
	RetryAfter time.Duration
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func fail(code, format string, a ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, a...)}
}

// Resolver looks names up. *net.Resolver satisfies it.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// Policy is one extension's reach.
type Policy struct {
	Hosts      []string // the manifest's hosts, lower case
	Internet   bool
	SelfSigned bool
}

// Request is one outgoing call. Header values may carry secrets.
type Request struct {
	Method string
	URL    string
	Header map[string]string
	Body   []byte
}

// Response is a completed call; Body is never truncated (too big = error).
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Guard performs requests under the policy. Zero values of the optional
// fields pick the defaults; Dial, Resolver and Own are injectable for tests.
type Guard struct {
	Resolver      Resolver
	Own           func() []netip.Addr // the box's own addresses, read per connect
	Dial          func(ctx context.Context, network, addr string) (net.Conn, error)
	Timeout       time.Duration
	MaxBody       int
	RatePerMinute int
	MaxConcurrent int
	Now           func() time.Time

	mu   sync.Mutex
	hits map[string][]time.Time
	sem  chan struct{}
}

func (g *Guard) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

func (g *Guard) timeout() time.Duration {
	if g.Timeout > 0 {
		return g.Timeout
	}
	return DefaultTimeout
}

func (g *Guard) maxBody() int {
	if g.MaxBody > 0 {
		return g.MaxBody
	}
	return DefaultMaxBody
}

// admit applies the per-extension rate and the global concurrency cap.
func (g *Guard) admit(extID string) (release func(), err *Error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.sem == nil {
		n := g.MaxConcurrent
		if n <= 0 {
			n = DefaultConcurrent
		}
		g.sem = make(chan struct{}, n)
		g.hits = map[string][]time.Time{}
	}
	limit := g.RatePerMinute
	if limit <= 0 {
		limit = DefaultRatePerMinute
	}
	now := g.now()
	cut := now.Add(-time.Minute)
	if len(g.hits) > sweepAbove {
		// Callers may bring their own ids (a probe of a manifest that is not
		// installed), so forget the ones whose window is over.
		for k, l := range g.hits {
			if len(l) == 0 || !l[len(l)-1].After(cut) {
				delete(g.hits, k)
			}
		}
	}
	h := g.hits[extID][:0:0]
	for _, t := range g.hits[extID] {
		if t.After(cut) {
			h = append(h, t)
		}
	}
	if len(h) >= limit {
		g.hits[extID] = h
		e := fail(CodeRateLimited, "too many requests for this extension")
		e.RetryAfter = h[0].Add(time.Minute).Sub(now)
		return nil, e
	}
	select {
	case g.sem <- struct{}{}:
	default:
		return nil, fail(CodeBusy, "too many requests in flight")
	}
	g.hits[extID] = append(h, now)
	return func() { <-g.sem }, nil
}

var headerAllow = map[string]bool{
	"accept": true, "accept-language": true, "content-type": true,
	"user-agent": true, "authorization": true,
}

func headerOK(name string) bool {
	n := strings.ToLower(name)
	return headerAllow[n] || strings.HasPrefix(n, "x-") && !strings.HasPrefix(n, "x-forwarded-") && n != "x-real-ip"
}

func normHost(h string) string { return strings.TrimSuffix(strings.ToLower(h), ".") }

// check validates the request's shape against the policy (before any
// network access).
func check(p Policy, r Request, maxBody int) (*url.URL, *Error) {
	switch r.Method {
	case http.MethodGet, http.MethodPost, http.MethodPut:
	default:
		return nil, fail(CodeBadRequest, "method %q is not allowed", r.Method)
	}
	u, err := url.Parse(r.URL)
	if err != nil || u.Opaque != "" {
		return nil, fail(CodeBadRequest, "not a valid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fail(CodeBadRequest, "only http and https")
	}
	if u.User != nil {
		return nil, fail(CodeBadRequest, "credentials in the URL are not allowed")
	}
	h := normHost(u.Hostname())
	if h == "" {
		return nil, fail(CodeBadRequest, "no host")
	}
	if ps := u.Port(); ps != "" {
		if n, err := strconv.Atoi(ps); err != nil || n < 1 || n > 65535 {
			return nil, fail(CodeBadRequest, "bad port")
		}
	}
	ok := false
	for _, l := range p.Hosts {
		if normHost(l) == h {
			ok = true
			break
		}
	}
	if !ok {
		return nil, fail(CodeHostNotAllow, "host %q is not listed by the extension", h)
	}
	if len(r.Body) > maxBody {
		return nil, fail(CodeTooLarge, "request body is too large")
	}
	for k, v := range r.Header {
		if !headerOK(k) {
			return nil, fail(CodeBadRequest, "header %q is not allowed", k)
		}
		if strings.ContainsAny(v, "\r\n") || strings.ContainsAny(k, "\r\n") {
			return nil, fail(CodeBadRequest, "bad header")
		}
	}
	return u, nil
}

// Do performs the request for extension extID.
func (g *Guard) Do(ctx context.Context, extID string, p Policy, r Request) (*Response, error) {
	u, e := check(p, r, g.maxBody())
	if e != nil {
		return nil, e
	}
	release, e := g.admit(extID)
	if e != nil {
		return nil, e
	}
	defer release()

	ctx, cancel := context.WithTimeout(ctx, g.timeout())
	defer cancel()

	client := g.client(p, u)
	var body io.Reader
	if len(r.Body) > 0 {
		body = bytes.NewReader(r.Body)
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, u.String(), body)
	if err != nil {
		return nil, fail(CodeBadRequest, "not a valid request")
	}
	for k, v := range r.Header {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, g.mapErr(ctx, err)
	}
	defer resp.Body.Close()
	max := g.maxBody()
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(max)+1))
	if err != nil {
		return nil, g.mapErr(ctx, err)
	}
	if len(data) > max {
		return nil, fail(CodeTooLarge, "response is larger than %d bytes", max)
	}
	return &Response{Status: resp.StatusCode, Header: resp.Header.Clone(), Body: data}, nil
}

func (g *Guard) mapErr(ctx context.Context, err error) error {
	var pe *Error
	if errors.As(err, &pe) {
		return pe
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return fail(CodeTimeout, "no answer in time")
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return fail(CodeTimeout, "no answer in time")
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	// url.Error text may contain the URL (query = secrets): give a generic one.
	return fail(CodeUnreachable, "the host could not be reached")
}

// client builds a throw-away client: one transport per call, no keep-alive,
// no proxy from the environment, no transparent decompression.
func (g *Guard) client(p Policy, first *url.URL) *http.Client {
	origin := first
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return g.dial(ctx, network, addr, p, origin.Scheme)
		},
		DisableKeepAlives:      true,
		DisableCompression:     true,
		ResponseHeaderTimeout:  g.timeout(),
		TLSHandshakeTimeout:    g.timeout(),
		MaxResponseHeaderBytes: 16 << 10,
	}
	if p.SelfSigned {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12} //nolint:gosec // explicit per-extension opt-in
	}
	return &http.Client{
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > MaxRedirects {
				return fail(CodeRedirect, "too many redirects")
			}
			if req.URL.Scheme != origin.Scheme || normHost(req.URL.Hostname()) != normHost(origin.Hostname()) || portOf(req.URL) != portOf(origin) {
				return fail(CodeRedirect, "redirect to another host, port or scheme is refused")
			}
			return nil
		},
	}
}

func portOf(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

func (g *Guard) ownSet() map[netip.Addr]bool {
	m := map[netip.Addr]bool{}
	if g.Own == nil {
		return m
	}
	for _, a := range g.Own() {
		m[a.Unmap()] = true
		m[a] = true
	}
	return m
}

// dial resolves addr's host, judges EVERY answer and connects to a vetted
// literal address, never to the name (so a second lookup cannot differ).
func (g *Guard) dial(ctx context.Context, network, addr string, p Policy, scheme string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fail(CodeBadRequest, "bad address")
	}
	host = normHost(host)
	listed := false
	for _, l := range p.Hosts {
		if normHost(l) == host {
			listed = true
		}
	}
	if !listed {
		return nil, fail(CodeHostNotAllow, "host %q is not listed by the extension", host)
	}
	var addrs []netip.Addr
	if a, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{a}
	} else {
		if ambiguousName(host) {
			return nil, fail(CodeAddress, "numeric host spellings are not allowed")
		}
		res := g.Resolver
		if res == nil {
			res = net.DefaultResolver
		}
		addrs, err = res.LookupNetIP(ctx, "ip", host)
		if err != nil || len(addrs) == 0 {
			return nil, fail(CodeUnreachable, "the host name could not be resolved")
		}
	}
	own := g.ownSet()
	for _, a := range addrs {
		if r := Classify(a, own, p.Internet); r != ReasonOK {
			return nil, fail(CodeAddress, "host %q resolves to a forbidden address (%s)", host, r)
		}
	}
	if scheme == "http" && p.Internet {
		// Plain HTTP stays on the LAN; a public address needs HTTPS.
		for _, a := range addrs {
			if Classify(a, own, false) != ReasonOK {
				return nil, fail(CodeAddress, "host %q is public: use https", host)
			}
		}
	}
	dial := g.Dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: g.timeout()}).DialContext
	}
	var last error
	for _, a := range addrs {
		c, err := dial(ctx, network, net.JoinHostPort(a.Unmap().String(), port))
		if err == nil {
			return c, nil
		}
		last = err
	}
	return nil, last
}
