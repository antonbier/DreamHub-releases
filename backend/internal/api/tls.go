package api

import (
	"net/http"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
)

// handleTLS: whether the HTTPS port is on, and what a person needs to check
// the box's CA (docs/PLAN_LIVE_TV.md, L5). Nothing in it is secret.
func handleTLS(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if d.TLS == nil {
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"enabled": false})
			return
		}
		a := d.TLS.Get()
		if a == nil {
			// Switched on, but the box's clock is not set yet.
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"enabled": true, "ready": false, "port": d.TLS.Port})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"enabled": true, "ready": true, "port": d.TLS.Port, "ca": a.Info(), "secure": r.TLS != nil})
	}
}

// handleTLSCA serves the CA certificate to be trusted on a device.
func handleTLSCA(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a := d.TLS.Get()
		if a == nil {
			httpx.WriteError(w, r, http.StatusNotFound, "not_found", "the box has no certificate authority (HTTPS is off or not ready)")
			return
		}
		w.Header().Set("Content-Type", "application/x-x509-ca-cert")
		w.Header().Set("Content-Disposition", `attachment; filename="DreamHub-CA.crt"`)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(a.CAPEM())
	}
}
