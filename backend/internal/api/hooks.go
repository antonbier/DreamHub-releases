package api

import (
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/extdecl"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
)

// hooksPrefix is the one place the CSRF header is not required: the URL
// secret is the credential, and the caller is a script, not a browser.
const hooksPrefix = "/api/v1/hooks/"

// handleHook is POST /api/v1/hooks/{id}/{secret} (X5). It sits outside the
// login on purpose, so it is strict about everything else: JSON only, a
// small body, no browser cross-origin calls, and one answer for every kind
// of "not allowed" (unknown extension, no webhook, wrong or rotated secret).
// Neither the secret nor the body is logged, and the answer never repeats
// either.
func handleHook(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// A browser page cannot make a script's call: refuse any Origin that
		// is not this host (requests from scripts carry none).
		if origin := r.Header.Get("Origin"); origin != "" {
			if u, err := url.Parse(origin); err != nil || !strings.EqualFold(u.Host, r.Host) {
				httpx.WriteError(w, r, http.StatusForbidden, "csrf_failed", "cross-origin calls are not allowed")
				return
			}
		}
		if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
			httpx.WriteError(w, r, http.StatusUnsupportedMediaType, "unsupported_media_type", "send the body as application/json")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, extdecl.MaxHookBody)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				httpx.WriteError(w, r, http.StatusRequestEntityTooLarge, "body_too_large", "the body is larger than "+strconv.Itoa(extdecl.MaxHookBody)+" bytes")
				return
			}
			httpx.WriteError(w, r, http.StatusBadRequest, "bad_body", "the body could not be read")
			return
		}
		from, _, splitErr := net.SplitHostPort(r.RemoteAddr)
		if splitErr != nil {
			from = r.RemoteAddr
		}
		err = d.Hooks.Receive(r.Context(), extdecl.Delivery{ID: r.PathValue("id"), Secret: r.PathValue("secret"), From: from, Body: body})
		var he *extdecl.HookError
		switch {
		case err == nil:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"ok":true}` + "\n"))
		case errors.As(err, &he):
			switch he.Code {
			case extdecl.HookRateLimited:
				w.Header().Set("Retry-After", strconv.Itoa(int(he.RetryAfter.Seconds())+1))
				httpx.WriteError(w, r, http.StatusTooManyRequests, "rate_limited", "too many calls; try again later")
			case extdecl.HookPaused:
				httpx.WriteError(w, r, http.StatusConflict, "paused", "the extension is paused")
			case extdecl.HookBadBody:
				httpx.WriteError(w, r, http.StatusBadRequest, "bad_body", "the body must be one JSON object")
			case extdecl.HookTooLarge:
				httpx.WriteError(w, r, http.StatusRequestEntityTooLarge, "body_too_large", "the body is too large")
			default:
				httpx.WriteError(w, r, http.StatusNotFound, "not_found", "no such webhook")
			}
		default:
			d.Logger.Error("webhook failed", "requestId", httpx.RequestID(r.Context()))
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "the call could not be handled")
		}
	}
}
