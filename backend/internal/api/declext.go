package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/antonbier/DreamHub/backend/internal/extdecl"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

const declPrefix = "/api/v1/declarative-extensions"

// registerDeclExtRoutes mounts the management routes of declarative
// extensions (X7, docs/assistant/DECLARATIVE_EXTENSIONS_PLAN.md). All need
// extensions.manage (corePerms). Every change is plan -> apply; secret values
// travel only into a plan's closure and are never returned or logged. Assistant
// tokens stay out of all of them (identity.go): an assistant proposes through
// the capability catalog, a person confirms.
func registerDeclExtRoutes(mux httpx.Mux, d Deps) {
	mux.HandleFunc("GET "+declPrefix, handleDeclList(d))
	mux.HandleFunc("GET "+declPrefix+"/{id}", handleDeclGet(d))
	mux.HandleFunc("POST "+declPrefix+"/plan", handleDeclPlan(d))
	mux.HandleFunc("POST "+declPrefix+"/dry-run", handleDeclDryRun(d))
	mux.HandleFunc("POST "+declPrefix+"/{id}/enabled/plan", handleDeclEnabledPlan(d))
	mux.HandleFunc("POST "+declPrefix+"/{id}/remove/plan", handleDeclRemovePlan(d))
	mux.HandleFunc("POST "+declPrefix+"/{id}/secrets/{name}/plan", handleDeclSecretPlan(d))
	mux.HandleFunc("POST "+declPrefix+"/{id}/webhook/plan", handleDeclWebhookPlan(d))
}

// declView is one stored extension as the management screen shows it. It
// carries which secrets have a value, never the values.
type declView struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Enabled      bool           `json:"enabled"`
	PausedReason string         `json:"pausedReason,omitempty"`
	Revision     int            `json:"revision"`
	Summary      map[string]any `json:"summary"`
	Secrets      []declSecret   `json:"secrets"`
	Webhook      *declWebhook   `json:"webhook,omitempty"`
	// Manifest is the document itself (it holds no secret values), for the
	// editor and the export.
	Manifest extdecl.Manifest `json:"manifest"`
	Updated  string           `json:"updatedAt"`
}

type declSecret struct {
	Name string `json:"name"`
	Set  bool   `json:"set"`
}

type declWebhook struct {
	Event  string   `json:"event"`
	Params []string `json:"params"`
	Set    bool     `json:"set"`
	// Path is the URL path without the secret (the secret is shown once,
	// when it is created).
	Path string `json:"path"`
}

func toDeclView(st extdecl.Stored) declView {
	m := st.Manifest
	v := declView{ID: m.ID, Name: m.Name, Enabled: st.Enabled, PausedReason: st.PausedReason, Revision: st.Revision,
		Summary: extdecl.Describe(m), Manifest: m, Secrets: []declSecret{}, Updated: st.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z")}
	for _, name := range m.Secrets {
		set := false
		for _, s := range st.SecretsSet {
			set = set || s == name
		}
		v.Secrets = append(v.Secrets, declSecret{Name: name, Set: set})
	}
	if m.Webhook != nil {
		v.Webhook = &declWebhook{Event: m.Webhook.Event, Params: append([]string{}, m.Webhook.Params...), Set: st.WebhookSet, Path: hooksPrefix + m.ID + "/"}
	}
	return v
}

func writeDeclError(d Deps, w http.ResponseWriter, r *http.Request, err error) {
	var ve *extdecl.ValidationError
	switch {
	case errors.As(err, &ve):
		httpx.WriteErrorDetails(w, r, http.StatusUnprocessableEntity, "invalid_extension", "the extension is not valid", map[string]any{"issues": ve.Issues})
	case errors.Is(err, extdecl.ErrForbidden):
		httpx.WriteError(w, r, http.StatusForbidden, "forbidden", "this profile may not manage extensions")
	case errors.Is(err, store.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, "extension_not_found", "no such extension")
	case errors.Is(err, extdecl.ErrExists):
		httpx.WriteError(w, r, http.StatusConflict, "extension_exists", "an extension with this id exists")
	case errors.Is(err, extdecl.ErrLimit):
		httpx.WriteError(w, r, http.StatusConflict, "too_many_extensions", "the box has the maximum number of extensions")
	case errors.Is(err, extdecl.ErrIDChanged):
		httpx.WriteError(w, r, http.StatusUnprocessableEntity, "extension_id_changed", "the id of an extension cannot change")
	case errors.Is(err, extdecl.ErrUnknownSecret):
		httpx.WriteError(w, r, http.StatusUnprocessableEntity, "unknown_secret", "the manifest declares no such secret")
	case errors.Is(err, extdecl.ErrBadSecret):
		httpx.WriteError(w, r, http.StatusUnprocessableEntity, "invalid_secret", "the secret value is empty, too long or has control characters")
	case errors.Is(err, extdecl.ErrNoWebhook):
		httpx.WriteError(w, r, http.StatusUnprocessableEntity, "no_webhook", "the extension declares no webhook")
	default:
		d.Logger.Error("extension request failed", "requestId", httpx.RequestID(r.Context()), "error", err)
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not handle the extension")
	}
}

// readManifest reads a request whose body is {"manifest": <document>}; the
// raw document goes to Parse, which refuses everything outside the vocabulary.
func readManifest(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, extdecl.MaxManifestBytes+4096))
	if err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "the body could not be read")
		return nil, false
	}
	var body struct {
		Manifest json.RawMessage `json:"manifest"`
	}
	if json.Unmarshal(raw, &body) != nil || len(body.Manifest) == 0 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"manifest": {...}}`)
		return nil, false
	}
	return body.Manifest, true
}

func handleDeclList(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := d.DeclExt.List(r.Context(), perms(r))
		if err != nil {
			writeDeclError(d, w, r, err)
			return
		}
		out := make([]declView, 0, len(list))
		for _, st := range list {
			out = append(out, toDeclView(st))
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"extensions": out})
	}
}

func handleDeclGet(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		st, err := d.DeclExt.Get(r.Context(), perms(r), r.PathValue("id"))
		if err != nil {
			writeDeclError(d, w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, toDeclView(st))
	}
}

// existingDecl returns the stored extension for id, or nil.
func (d Deps) existingDecl(ctx context.Context, p perm.Set, id string) (*extdecl.Stored, error) {
	return d.DeclExt.Existing(ctx, p, id)
}

func digest(parts ...string) string { return extdecl.Digest(parts...) }

// handleDeclPlan makes the plan to add the manifest, or - when its id exists -
// to change that extension, with the diff and everything it widens. The plan
// builder is shared with the assistant capability extension.propose.
func handleDeclPlan(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, ok := readManifest(w, r)
		if !ok {
			return
		}
		pl := &extdecl.Planner{Service: d.DeclExt, Plans: d.Plans, After: d.afterDeclChange}
		p, err := pl.Upsert(r.Context(), current(r), raw)
		if err != nil {
			writeDeclError(d, w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": p})
	}
}

func declNeed(p perm.Set) error {
	if !p.Has(perm.ExtensionsManage) {
		return extdecl.ErrForbidden
	}
	return nil
}

// declFailure maps a service error raised while applying to a plan failure.
func declFailure(err error) error { return extdecl.PlanFailure(err) }

// afterDeclChange brings the catalog's action entries in step at once
// (otherwise the poller does within seconds).
func (d Deps) afterDeclChange(ctx context.Context) {
	if d.DeclPoller != nil && d.DeclPoller.Actions != nil {
		d.DeclPoller.Actions.Sync(ctx)
	}
}

// probeView is what a probe returns for one source: only values the manifest
// picks, cleaned as the card cleans them.
type probeView struct {
	Source    string         `json:"source"`
	Reachable bool           `json:"reachable"`
	Code      string         `json:"code,omitempty"`
	Message   string         `json:"message,omitempty"`
	Fields    map[string]any `json:"fields,omitempty"`
}

// handleDeclDryRun fetches every source once, read-only and only from the
// listed hosts, and shows the card as it would look. Actions never run, nothing
// is stored. It needs the permission to create the extension.
func handleDeclDryRun(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, ok := readManifest(w, r)
		if !ok {
			return
		}
		ctx, user, p := r.Context(), current(r), perms(r)
		if err := declNeed(p); err != nil {
			writeDeclError(d, w, r, err)
			return
		}
		if d.DeclPoller == nil {
			httpx.WriteError(w, r, http.StatusServiceUnavailable, "unavailable", "extensions are not available")
			return
		}
		m, _, err := d.DeclExt.Canonical(raw)
		if err != nil {
			writeDeclError(d, w, r, err)
			return
		}
		old, err := d.existingDecl(ctx, p, m.ID)
		if err != nil {
			writeDeclError(d, w, r, err)
			return
		}
		var oldM *extdecl.Manifest
		if old != nil {
			oldM = &old.Manifest
		}
		views := d.DeclPoller.Probe(ctx, user, m, d.DeclExt.SecretsFor(oldM, m))
		out := make([]probeView, 0, len(views))
		for _, v := range views {
			out = append(out, probeView{Source: v.Source, Reachable: v.Reachable, Code: v.Code, Message: v.Message, Fields: v.Fields})
		}
		card := extdecl.Render(m, false, views, nil)
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"sources": out, "card": card})
	}
}

func handleDeclEnabledPlan(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Enabled *bool `json:"enabled"`
		}
		if err := httpx.DecodeJSON(r, &body); err != nil || body.Enabled == nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"enabled": true|false}`)
			return
		}
		ctx, user, p := r.Context(), current(r), perms(r)
		st, err := d.DeclExt.Get(ctx, p, r.PathValue("id"))
		if err != nil {
			writeDeclError(d, w, r, err)
			return
		}
		id, enabled, was := st.Manifest.ID, *body.Enabled, st.Enabled
		if enabled == was {
			code, msg := "already_paused", "the extension is already paused"
			if enabled {
				code, msg = "already_running", "the extension is already running"
			}
			httpx.WriteError(w, r, http.StatusConflict, code, msg)
			return
		}
		verb := "Resume"
		if !enabled {
			verb = "Pause"
		}
		draft := plan.Draft{
			Action:      "extension.declarative.enabled",
			Summary:     verb + " extension " + st.Manifest.Name,
			Detail:      map[string]any{"id": id, "enabled": enabled},
			Changes:     []plan.Change{{Type: "extension.enabled", Before: map[string]any{"id": id, "name": st.Manifest.Name, "enabled": was}, After: map[string]any{"id": id, "name": st.Manifest.Name, "enabled": enabled}}},
			Fingerprint: digest("enabled", id, fmt.Sprint(st.Revision, was)),
			Current: func(ctx context.Context) (string, error) {
				cur, err := d.DeclExt.Get(ctx, p, id)
				if err != nil {
					return "gone", nil
				}
				return digest("enabled", id, fmt.Sprint(cur.Revision, cur.Enabled)), nil
			},
			Execute: func(ctx context.Context) error {
				if err := d.DeclExt.SetEnabled(ctx, user, perm.For(user), id, enabled); err != nil {
					return declFailure(err)
				}
				return nil
			},
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": d.Plans.Create(ctx, user, draft)})
	}
}

func handleDeclRemovePlan(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, user, p := r.Context(), current(r), perms(r)
		st, err := d.DeclExt.Get(ctx, p, r.PathValue("id"))
		if err != nil {
			writeDeclError(d, w, r, err)
			return
		}
		id := st.Manifest.ID
		draft := plan.Draft{
			Action:      "extension.declarative.delete",
			Summary:     "Remove extension " + st.Manifest.Name,
			Detail:      map[string]any{"id": id, "hosts": st.Manifest.Hosts},
			Changes:     []plan.Change{{Type: "extension.remove", Before: extdecl.Describe(st.Manifest)}},
			Fingerprint: digest("remove", id, fmt.Sprint(st.Revision)),
			Current: func(ctx context.Context) (string, error) {
				cur, err := d.DeclExt.Get(ctx, p, id)
				if err != nil {
					return "gone", nil
				}
				return digest("remove", id, fmt.Sprint(cur.Revision)), nil
			},
			Execute: func(ctx context.Context) error {
				if err := d.DeclExt.Delete(ctx, user, perm.For(user), id); err != nil {
					return declFailure(err)
				}
				d.afterDeclChange(ctx)
				return nil
			},
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": d.Plans.Create(ctx, user, draft)})
	}
}

// handleDeclSecretPlan plans setting (value given) or clearing (clear: true)
// one secret. The value lives only in the plan's closure until it is applied
// or expires; the preview and the change log carry the name only.
func handleDeclSecretPlan(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Value string `json:"value"`
			Clear bool   `json:"clear"`
		}
		if err := httpx.DecodeJSON(r, &body); err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"value": "..."} or {"clear": true}`)
			return
		}
		ctx, user, p := r.Context(), current(r), perms(r)
		st, err := d.DeclExt.Get(ctx, p, r.PathValue("id"))
		if err != nil {
			writeDeclError(d, w, r, err)
			return
		}
		id, name := st.Manifest.ID, r.PathValue("name")
		declared := false
		for _, s := range st.Manifest.Secrets {
			declared = declared || s == name
		}
		if !declared {
			writeDeclError(d, w, r, extdecl.ErrUnknownSecret)
			return
		}
		value, clear := body.Value, body.Clear
		if !clear {
			// Validate now so the person hears it before confirming.
			if err := extdecl.CheckSecretValue(value); err != nil {
				writeDeclError(d, w, r, err)
				return
			}
		}
		verb := "Set"
		if clear {
			verb = "Clear"
		}
		draft := plan.Draft{
			Action:      "extension.declarative.secret",
			Summary:     verb + " secret " + name + " of extension " + st.Manifest.Name,
			Detail:      map[string]any{"id": id, "secret": name},
			Changes:     []plan.Change{{Type: "extension.secret", After: map[string]any{"extension": id, "secret": name, "clear": clear}}},
			Fingerprint: digest("secret", id, name, fmt.Sprint(st.Revision)),
			Current: func(ctx context.Context) (string, error) {
				cur, err := d.DeclExt.Get(ctx, p, id)
				if err != nil {
					return "gone", nil
				}
				return digest("secret", id, name, fmt.Sprint(cur.Revision)), nil
			},
			Execute: func(ctx context.Context) error {
				var err error
				if clear {
					err = d.DeclExt.ClearSecret(ctx, user, perm.For(user), id, name)
				} else {
					err = d.DeclExt.SetSecret(ctx, user, perm.For(user), id, name, value)
				}
				return declFailure(err)
			},
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": d.Plans.Create(ctx, user, draft)})
	}
}

// handleDeclWebhookPlan plans creating or rotating the webhook secret. The
// new secret appears once, in the apply answer (data.path), and is never
// stored in readable form; the old one stops working at once.
func handleDeclWebhookPlan(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, user, p := r.Context(), current(r), perms(r)
		st, err := d.DeclExt.Get(ctx, p, r.PathValue("id"))
		if err != nil {
			writeDeclError(d, w, r, err)
			return
		}
		if st.Manifest.Webhook == nil {
			writeDeclError(d, w, r, extdecl.ErrNoWebhook)
			return
		}
		id, had := st.Manifest.ID, st.WebhookSet
		var secret string
		draft := plan.Draft{
			Action:      "extension.declarative.webhook",
			Summary:     "Create or rotate the webhook secret of extension " + st.Manifest.Name,
			Detail:      map[string]any{"id": id},
			Changes:     []plan.Change{{Type: "extension.webhook", After: map[string]any{"extension": id, "event": st.Manifest.Webhook.Event, "rotate": had}}},
			Fingerprint: digest("webhook", id, fmt.Sprint(st.Revision, had)),
			Current: func(ctx context.Context) (string, error) {
				cur, err := d.DeclExt.Get(ctx, p, id)
				if err != nil {
					return "gone", nil
				}
				return digest("webhook", id, fmt.Sprint(cur.Revision, cur.WebhookSet)), nil
			},
			Execute: func(ctx context.Context) error {
				s, err := d.DeclExt.RotateWebhook(ctx, user, perm.For(user), id)
				if err != nil {
					return declFailure(err)
				}
				secret = s
				return nil
			},
			Result: func() any {
				return map[string]any{"extension": id, "path": hooksPrefix + id + "/" + secret}
			},
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": d.Plans.Create(ctx, user, draft)})
	}
}
