package peer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// csrfHeader is what DreamHub wants on every changing request
// (httpx.CSRFHeader; not imported to keep this package free of the router).
const csrfHeader = "X-DreamHub-Request"

// HTTPClient is the real Client.
type HTTPClient struct {
	HTTP *http.Client
}

// NewHTTPClient returns a client with a short timeout: pairing is
// interactive and a box that is off must not hang the hub.
func NewHTTPClient() *HTTPClient {
	return &HTTPClient{HTTP: &http.Client{Timeout: 8 * time.Second}}
}

func (c *HTTPClient) do(ctx context.Context, method, baseURL, path, token string, body, out any) error {
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(baseURL, "/")+"/api/v1/peer"+path, rd)
	if err != nil {
		return ErrUnreachable
	}
	req.Header.Set(csrfHeader, "1")
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return ErrUnreachable
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized && token != "":
		return ErrUnauthorized
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusUnauthorized:
		return ErrNoPeer
	case resp.StatusCode == http.StatusConflict:
		return ErrNotPairing
	case resp.StatusCode == http.StatusForbidden:
		return ErrBadCode
	case resp.StatusCode != http.StatusOK:
		return ErrNoPeer
	}
	// Peer answers are small; an address that streams without end (a
	// camera, a media server) must not fill the memory.
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
		return ErrNoPeer
	}
	return nil
}

func (c *HTTPClient) Info(ctx context.Context, baseURL string) (Info, error) {
	var i Info
	err := c.do(ctx, http.MethodGet, baseURL, "/info", "", nil, &i)
	if err == nil && i.API == 0 {
		return Info{}, ErrNoPeer // JSON of something else
	}
	return i, err
}

func (c *HTTPClient) Pair(ctx context.Context, baseURL, code, hubName string) (PairResult, error) {
	var r PairResult
	err := c.do(ctx, http.MethodPost, baseURL, "/pair", "", map[string]string{"code": code, "hubName": hubName}, &r)
	if err == nil && r.Token == "" {
		return PairResult{}, ErrNoPeer
	}
	return r, err
}

func (c *HTTPClient) Capabilities(ctx context.Context, baseURL, token string) (Capabilities, error) {
	var r Capabilities
	err := c.do(ctx, http.MethodGet, baseURL, "/capabilities", token, nil, &r)
	if errors.Is(err, ErrNoPeer) {
		return Capabilities{}, ErrNoPeer
	}
	return r, err
}

// maxTakeoverFile bounds the answer that carries a backup file (a restore
// upload may be as big).
const maxTakeoverFile = 5 << 20

// doTakeover is do for the takeover calls: the other end's own error code
// comes back as a RemoteError, a 202 as ErrTakeoverPending (with out still
// filled), and the file may be megabytes.
func (c *HTTPClient) doTakeover(ctx context.Context, method, baseURL, path, token string, body, out any) error {
	var rd io.Reader = http.NoBody
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(baseURL, "/")+"/api/v1/peer"+path, rd)
	if err != nil {
		return ErrUnreachable
	}
	req.Header.Set(csrfHeader, "1")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return ErrUnreachable
	}
	defer resp.Body.Close()
	lr := io.LimitReader(resp.Body, maxTakeoverFile)
	switch resp.StatusCode {
	case http.StatusOK, http.StatusAccepted:
		if out != nil {
			if err := json.NewDecoder(lr).Decode(out); err != nil {
				return ErrNoPeer
			}
		}
		if resp.StatusCode == http.StatusAccepted {
			return ErrTakeoverPending
		}
		return nil
	case http.StatusNoContent:
		return nil
	case http.StatusUnauthorized:
		return ErrUnauthorized
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		// An older DreamHub has no such route; a known one answers its own
		// code (takeover_not_found) below.
		var e struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if json.NewDecoder(lr).Decode(&e) == nil && e.Error.Code == "takeover_not_found" {
			return ErrTakeoverGone
		}
		return ErrNoPeer
	}
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.NewDecoder(lr).Decode(&e) != nil || e.Error.Code == "" {
		return ErrNoPeer
	}
	if e.Error.Code == "takeover_declined" {
		return ErrTakeoverDeclined
	}
	return &RemoteError{Status: resp.StatusCode, Code: e.Error.Code}
}

func (c *HTTPClient) TakeoverKey(ctx context.Context, baseURL, token string) (TakeoverKey, error) {
	var k TakeoverKey
	err := c.doTakeover(ctx, http.MethodPost, baseURL, "/takeover/key", token, map[string]any{}, &k)
	if err == nil && len(k.PublicKey) == 0 {
		return TakeoverKey{}, ErrNoPeer
	}
	return k, err
}

func (c *HTTPClient) RequestTakeover(ctx context.Context, baseURL, token string, in TakeoverRequest) (TakeoverTicket, error) {
	var t TakeoverTicket
	err := c.doTakeover(ctx, http.MethodPost, baseURL, "/takeover", token, in, &t)
	if err == nil && t.ID == "" {
		return TakeoverTicket{}, ErrNoPeer
	}
	return t, err
}

func (c *HTTPClient) FetchTakeover(ctx context.Context, baseURL, token, id string) (TakeoverState, error) {
	var s TakeoverState
	err := c.doTakeover(ctx, http.MethodGet, baseURL, "/takeover/"+url.PathEscape(id), token, nil, &s)
	if err == nil && (s.State != TakeoverReady || len(s.File) == 0) {
		return TakeoverState{}, ErrNoPeer
	}
	return s, err
}

func (c *HTTPClient) CancelTakeover(ctx context.Context, baseURL, token, id string) error {
	return c.doTakeover(ctx, http.MethodDelete, baseURL, "/takeover/"+url.PathEscape(id), token, nil, nil)
}
