package api_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/extdecl"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/perm"
)

const hookManifest = `{"manifest":1,"id":"door-bell","name":"Doorbell","hosts":["bell.lan"],"webhook":{"event":"rang","params":["who"]}}`

// hookEnv creates the extension and its secret the way X7's routes will.
func hookEnv(t *testing.T) (*env, string) {
	t.Helper()
	e := newEnv(t)
	ctx := context.Background()
	u, err := e.store.EnsureDefaultUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	svc := &extdecl.Service{Store: e.store, Catalog: e.app.Capabilities}
	p := perm.Set{perm.ExtensionsManage: true}
	if _, err := svc.Create(ctx, u, p, []byte(hookManifest)); err != nil {
		t.Fatal(err)
	}
	secret, err := svc.RotateWebhook(ctx, u, p, "door-bell")
	if err != nil {
		t.Fatal(err)
	}
	return e, secret
}

// hook calls the URL like a script does: no CSRF header, no login.
func hook(t *testing.T, e *env, path, body string, more ...func(*http.Request)) (*http.Response, []byte) {
	t.Helper()
	return e.do(t, "POST", path, body, func(r *http.Request) {
		r.Header.Del(httpx.CSRFHeader)
		for _, m := range more {
			m(r)
		}
	})
}

func TestHookHTTP_ReachesSubscriberWithoutLoginOrCSRF(t *testing.T) {
	e, secret := hookEnv(t)
	// Auth on: the hook still needs no credentials, everything else does.
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"auth.enabled":true,"auth.username":"alice","auth.password":"correct horse"}}`, nil, 200, nil)
	if resp, _ := e.do(t, "GET", "/api/v1/settings", "", nil); resp.StatusCode != 401 {
		t.Fatalf("auth not on: %d", resp.StatusCode)
	}
	// The event entry appears with the poller's next tick (every 5 s).
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, ok := e.app.Capabilities.Get("ext.door_bell.rang"); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("webhook event never registered")
		}
		time.Sleep(50 * time.Millisecond)
	}
	got := make(chan capability.Occurrence, 1)
	if _, err := e.app.Capabilities.Subscribe("ext.door_bell.rang", func(o capability.Occurrence) { got <- o }); err != nil {
		t.Fatal(err)
	}
	resp, b := hook(t, e, "/api/v1/hooks/door-bell/"+secret, `{"who":"Anna","admin":"yes"}`)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if strings.Contains(string(b), secret) {
		t.Error("secret echoed")
	}
	select {
	case o := <-got:
		if o.Params["who"] != "Anna" || len(o.Params) != 1 {
			t.Errorf("params %v", o.Params)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no event")
	}
}

func TestHookHTTP_RefusalsLookAlike(t *testing.T) {
	e, secret := hookEnv(t)
	paths := []string{
		"/api/v1/hooks/door-bell/wrong",
		"/api/v1/hooks/door-bell/" + secret[:10],
		"/api/v1/hooks/nobody/" + secret,
		"/api/v1/hooks/nobody/wrong",
	}
	var first []byte
	for _, p := range paths {
		resp, b := hook(t, e, p, `{}`)
		if resp.StatusCode != 404 || errorCode(b) != "not_found" {
			t.Errorf("%s: %d %s", p, resp.StatusCode, b)
		}
		// Same words everywhere (the request id differs).
		if first == nil {
			first = b
		} else if msg(b) != msg(first) {
			t.Errorf("%s: distinguishable answer %s", p, b)
		}
		if strings.Contains(string(b), "wrong") || strings.Contains(string(b), secret) {
			t.Errorf("answer repeats the secret: %s", b)
		}
	}
}

func msg(b []byte) string {
	var v struct {
		Error struct{ Code, Message string }
	}
	_ = json.Unmarshal(b, &v)
	return v.Error.Code + "|" + v.Error.Message
}

func TestHookHTTP_StrictInputs(t *testing.T) {
	e, secret := hookEnv(t)
	path := "/api/v1/hooks/door-bell/" + secret
	ct := func(v string) func(*http.Request) { return func(r *http.Request) { r.Header.Set("Content-Type", v) } }

	// Non-JSON content types, before the secret is even looked at.
	for _, c := range []string{"text/plain", "application/x-www-form-urlencoded", "multipart/form-data", ""} {
		if resp, b := hook(t, e, path, `{"who":"a"}`, ct(c)); resp.StatusCode != 415 {
			t.Errorf("content type %q: %d %s", c, resp.StatusCode, b)
		}
	}
	if resp, _ := hook(t, e, "/api/v1/hooks/nobody/x", `{}`, ct("text/plain")); resp.StatusCode != 415 {
		t.Errorf("same refusal for unknown extensions: %d", resp.StatusCode)
	}
	// A charset parameter is fine.
	if resp, b := hook(t, e, path, `{"who":"a"}`, ct("application/json; charset=utf-8")); resp.StatusCode != 202 {
		t.Errorf("charset: %d %s", resp.StatusCode, b)
	}
	// Not JSON, not an object, oversize.
	if resp, b := hook(t, e, path, `who=Anna`); resp.StatusCode != 400 || errorCode(b) != "bad_body" {
		t.Errorf("not JSON: %d %s", resp.StatusCode, b)
	}
	if resp, b := hook(t, e, path, `[1,2]`); resp.StatusCode != 400 {
		t.Errorf("array: %d %s", resp.StatusCode, b)
	}
	big := `{"who":"` + strings.Repeat("a", extdecl.MaxHookBody) + `"}`
	if resp, b := hook(t, e, path, big); resp.StatusCode != 413 || errorCode(b) != "body_too_large" {
		t.Errorf("oversize: %d %s", resp.StatusCode, b)
	}
	if resp, _ := hook(t, e, "/api/v1/hooks/nobody/x", big); resp.StatusCode != 413 {
		t.Errorf("oversize for unknown extension must look the same: %d", resp.StatusCode)
	}
	// A browser page on another origin cannot call it.
	if resp, b := hook(t, e, path, `{}`, func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }); resp.StatusCode != 403 {
		t.Errorf("foreign origin: %d %s", resp.StatusCode, b)
	}
	// The Host check still applies.
	if resp, b := hook(t, e, path, `{}`, func(r *http.Request) { r.Host = "evil.example.com" }); resp.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("foreign host name: %d %s", resp.StatusCode, b)
	}
	// Only POST: a GET goes to the logged-in API, which has no such route.
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"auth.enabled":true,"auth.username":"alice","auth.password":"correct horse"}}`, nil, 200, nil)
	if resp, _ := e.do(t, "GET", path, "", nil); resp.StatusCode != 401 {
		t.Errorf("GET: %d", resp.StatusCode)
	}
}

func TestHookHTTP_PausedAndRateCap(t *testing.T) {
	e, secret := hookEnv(t)
	path := "/api/v1/hooks/door-bell/" + secret
	u, _ := e.store.EnsureDefaultUser(context.Background())
	svc := &extdecl.Service{Store: e.store}
	p := perm.Set{perm.ExtensionsManage: true}
	if err := svc.SetEnabled(context.Background(), u, p, "door-bell", false); err != nil {
		t.Fatal(err)
	}
	if resp, b := hook(t, e, path, `{}`); resp.StatusCode != 409 || errorCode(b) != "paused" {
		t.Errorf("paused: %d %s", resp.StatusCode, b)
	}
	svc.SetEnabled(context.Background(), u, p, "door-bell", true)
	for i := 0; i < extdecl.HookPerMinute; i++ {
		if resp, b := hook(t, e, path, `{}`); resp.StatusCode != 202 {
			t.Fatalf("call %d: %d %s", i, resp.StatusCode, b)
		}
	}
	resp, b := hook(t, e, path, `{}`)
	if resp.StatusCode != 429 || errorCode(b) != "rate_limited" || resp.Header.Get("Retry-After") == "" {
		t.Errorf("over the cap: %d %s", resp.StatusCode, b)
	}
}

func TestHookHTTP_GuessingGetsThrottled(t *testing.T) {
	e, _ := hookEnv(t)
	var last int
	for i := 0; i < extdecl.HookFailsPerMinute+2; i++ {
		resp, _ := hook(t, e, "/api/v1/hooks/door-bell/guess"+string(rune('a'+i)), `{}`)
		last = resp.StatusCode
	}
	if last != 429 {
		t.Errorf("after many wrong secrets: %d", last)
	}
}

func TestHookHTTP_AssistantTokensStayOut(t *testing.T) {
	e, secret := hookEnv(t)
	tok, _ := newKindToken(t, e, "mcp", "")
	// There is no management route for webhooks yet (X7); an assistant token
	// gets nowhere near the REST API in any case.
	for _, p := range []string{"/api/v1/extensions", "/api/v1/extensions/door-bell/webhook"} {
		resp, _ := e.do(t, "POST", p, `{}`, func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) })
		if resp.StatusCode != 403 && resp.StatusCode != 404 {
			t.Errorf("%s: %d", p, resp.StatusCode)
		}
	}
	_ = secret
}

// The request log line carries the path, which holds the secret.
func TestHookHTTP_SecretNotInRequestLog(t *testing.T) {
	var sb strings.Builder
	logger := slog.New(slog.NewTextHandler(&sb, nil))
	h := httpx.RequestIDAndLogging(logger, time.Now, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }))
	req := httptest.NewRequest("POST", "/api/v1/hooks/door-bell/SECRET-VALUE-123", nil)
	h.ServeHTTP(httptest.NewRecorder(), req)
	if strings.Contains(sb.String(), "SECRET-VALUE-123") || !strings.Contains(sb.String(), "door-bell") {
		t.Errorf("log line: %s", sb.String())
	}
}
