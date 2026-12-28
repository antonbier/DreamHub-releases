package hubs

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/instances"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/status"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Adding, changing and removing a media server (L3b). Everything goes through
// a preview (the plan routes and the shared apply route); the key is read
// from the request into the plan's closure and nowhere else: it is not in a
// change, a warning, the change log or any answer.

// Error codes of the instance routes.
const (
	CodeLibraryBadInstance   = "library_bad_instance"
	CodeLibraryAddressKnown  = "library_address_known"
	CodeLibraryNoAddress     = "library_no_second_address"
	CodeLibraryNotEditable   = "library_not_editable"
	problemInstanceOffline   = "library.instanceUnreachable"
	problemInstanceKey       = "library.instanceUnauthorized"
	problemInstanceOtherSrv  = "library.instanceOtherServer"
	maxInstanceLibraries     = 100
	maxInstanceFallbackCount = 8
)

// libInstanceBody is what the three plan routes take. Pointers tell "not
// given" from "empty" on an edit.
type libInstanceBody struct {
	Op           string    `json:"op,omitempty"` // edit | remove, on instances/{id}/plan
	Kind         string    `json:"kind,omitempty"`
	Name         *string   `json:"name,omitempty"`
	URL          *string   `json:"url,omitempty"`
	FallbackURLs *[]string `json:"fallbackUrls,omitempty"`
	Secret       *string   `json:"secret,omitempty"`
	UserID       *string   `json:"userId,omitempty"`
	Dialect      *string   `json:"dialect,omitempty"`
	Libraries    *[]string `json:"libraries,omitempty"`
	PlayOnBox    *bool     `json:"playOnBox,omitempty"`
}

// instanceSettings is what the edit form needs. The key is never part of it.
type instanceSettings struct {
	ID           string   `json:"id,omitempty"`
	Slot         string   `json:"slot"`
	Kind         string   `json:"kind"`
	Dialect      string   `json:"dialect,omitempty"`
	Name         string   `json:"name"`
	URL          string   `json:"url"`
	FallbackURLs []string `json:"fallbackUrls"`
	UserID       string   `json:"userId,omitempty"`
	Libraries    []string `json:"libraries"`
	PlayOnBox    bool     `json:"playOnBox"`
	KeySet       bool     `json:"keySet"`
}

func (h *LibraryHub) instanceBad(w http.ResponseWriter, r *http.Request, field, code string) {
	httpx.WriteErrorDetails(w, r, http.StatusBadRequest, CodeLibraryBadInstance, "the server's details are not valid",
		map[string]httpx.FieldError{field: {Code: code}})
}

// cleanAddress accepts http(s) addresses with a host and no login inside.
func cleanAddress(s string) (string, bool) {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	if s == "" || len(s) > 300 {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	return s, true
}

func plainText(s string, max int) bool {
	if len(s) > max {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func cleanIDs(in []string) ([]string, bool) {
	if len(in) > maxInstanceLibraries {
		return nil, false
	}
	seen := map[string]bool{}
	var out []string
	for _, id := range in {
		id = strings.TrimSpace(id)
		if id == "" || len(id) > 80 || strings.ContainsAny(id, ", \t\r\n") || seen[id] {
			if id == "" || seen[id] {
				continue
			}
			return nil, false
		}
		seen[id] = true
		out = append(out, id)
	}
	sort.Strings(out)
	return out, true
}

// apply puts what the body gives onto a row, checking each part. It names the
// first bad field.
func (b libInstanceBody) apply(row *store.LibraryInstance) (field string, ok bool) {
	if b.Name != nil {
		n := strings.TrimSpace(*b.Name)
		if !plainText(n, 80) {
			return "name", false
		}
		row.Name = n
	}
	if b.URL != nil {
		u, ok := cleanAddress(*b.URL)
		if !ok {
			return "url", false
		}
		row.URL = u
	}
	if b.FallbackURLs != nil {
		var list []string
		for _, f := range *b.FallbackURLs {
			if strings.TrimSpace(f) == "" {
				continue
			}
			u, ok := cleanAddress(f)
			if !ok || len(list) >= maxInstanceFallbackCount {
				return "fallbackUrls", false
			}
			if u != row.URL {
				list = append(list, u)
			}
		}
		row.FallbackURLs = list
	}
	if b.Secret != nil {
		s := strings.TrimSpace(*b.Secret)
		if s == "" || !plainText(s, 512) {
			return "secret", false
		}
		row.Secret = s
	}
	if b.UserID != nil {
		u := strings.TrimSpace(*b.UserID)
		if !plainText(u, 120) {
			return "userId", false
		}
		row.UserID = u
	}
	if b.Dialect != nil {
		d := strings.TrimSpace(*b.Dialect)
		if d != "" && d != "jellyfin" && d != "emby" {
			return "dialect", false
		}
		row.Dialect = d
	}
	if b.Libraries != nil {
		ids, ok := cleanIDs(*b.Libraries)
		if !ok {
			return "libraries", false
		}
		row.Libraries = ids
	}
	if b.PlayOnBox != nil {
		row.PlayOnBox = *b.PlayOnBox
	}
	return "", true
}

// probe asks the server at an address who it is.
func (h *LibraryHub) probe(ctx context.Context, row store.LibraryInstance) (library.Identity, error) {
	d := h.Instances.Drivers[row.Kind]
	if d == nil {
		return library.Identity{}, library.ErrBadAnswer
	}
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return d.Identify(pctx, library.Conn{URL: row.URL, Secret: row.Secret, UserID: row.UserID, Dialect: row.Dialect})
}

func (h *LibraryHub) instanceProbeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, library.ErrUnauthorized):
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryUnauthorize, "the media server rejected the key; nothing was changed")
	case errors.Is(err, library.ErrUnreachable):
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryOffline, "the media server doesn't answer at this address; nothing was changed")
	default:
		httpx.WriteError(w, r, http.StatusBadGateway, CodeLibraryBadAnswer, "the address did not answer like a media server of this kind")
	}
}

// rowTarget finds the row a request names by slot or by instance id.
func (h *LibraryHub) rowTarget(w http.ResponseWriter, r *http.Request) (store.LibraryInstance, string, bool) {
	if h.Table == nil {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryNotEditable, "the servers cannot be changed here")
		return store.LibraryInstance{}, "", false
	}
	key := r.PathValue("id")
	rows, err := h.Table.Rows(r.Context())
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the servers")
		return store.LibraryInstance{}, "", false
	}
	for _, row := range rows {
		id, _ := h.Instances.Bound(r.Context(), row.Slot)
		if row.Slot == key || (id != "" && id == key) {
			return row, id, true
		}
	}
	httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such media server")
	return store.LibraryInstance{}, "", false
}

// instanceFingerprint is the state a preview was made from: which rows there
// are and where they point.
func (h *LibraryHub) instanceFingerprint(ctx context.Context) (string, error) {
	rows, err := h.Table.Rows(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, r := range rows {
		fmt.Fprintf(&b, "%s|%s|%s|%s|%d;", r.Slot, r.URL, strings.Join(r.FallbackURLs, ","), strings.Join(r.Libraries, ","), len(r.Secret))
	}
	return b.String(), nil
}

func (h *LibraryHub) settingsOf(ctx context.Context, row store.LibraryInstance, id string) instanceSettings {
	out := instanceSettings{ID: id, Slot: row.Slot, Kind: row.Kind, Dialect: row.Dialect, Name: row.Name, URL: row.URL,
		FallbackURLs: append([]string{}, row.FallbackURLs...), UserID: row.UserID, Libraries: append([]string{}, row.Libraries...),
		PlayOnBox: row.PlayOnBox, KeySet: row.Secret != ""}
	if inst, err := h.Instances.Get(ctx, row.Slot); err == nil && inst.Name != "" {
		out.Name = inst.Name
	}
	return out
}

// instanceSettingsRoute: what the edit form shows; the key only as "set".
func (h *LibraryHub) instanceSettingsRoute(w http.ResponseWriter, r *http.Request) {
	row, id, ok := h.rowTarget(w, r)
	if !ok {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, h.settingsOf(r.Context(), row, id))
}

// afterInstanceChange binds the slot to what answers now and starts a round.
func (h *LibraryHub) afterInstanceChange(ctx context.Context, slot string) {
	ictx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	_, _ = h.Instances.Identify(ictx, slot)
	h.Kick()
}

// planInstanceAdd previews adding a server — or, when the address answers
// with a server that is already there, adding it as another address of that
// one.
func (h *LibraryHub) planInstanceAdd(w http.ResponseWriter, r *http.Request) {
	if h.Table == nil {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryNotEditable, "the servers cannot be changed here")
		return
	}
	var body libInstanceBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", "expected the server's details")
		return
	}
	h.planAddBody(w, r, body)
}

// planAddBody is the add preview for details the caller has put together
// (the form's, or what a Plex sign-in found).
func (h *LibraryHub) planAddBody(w http.ResponseWriter, r *http.Request, body libInstanceBody) {
	if h.Table == nil {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryNotEditable, "the servers cannot be changed here")
		return
	}
	if h.Instances.Drivers[body.Kind] == nil {
		h.instanceBad(w, r, "kind", "unknown")
		return
	}
	if body.URL == nil {
		h.instanceBad(w, r, "url", "required")
		return
	}
	if body.Secret == nil {
		h.instanceBad(w, r, "secret", "required")
		return
	}
	row := store.LibraryInstance{Kind: body.Kind}
	if f, ok := body.apply(&row); !ok {
		h.instanceBad(w, r, f, "invalid")
		return
	}
	id, err := h.probe(r.Context(), row)
	if err != nil {
		h.instanceProbeError(w, r, err)
		return
	}
	iid := library.InstanceID(row.Kind, id.ServerID)
	if iid == "" {
		httpx.WriteError(w, r, http.StatusBadGateway, CodeLibraryBadAnswer, "the server gave no usable id")
		return
	}
	if row.Kind != "plex" {
		row.Dialect = id.Dialect
		if body.Dialect != nil && *body.Dialect != "" {
			row.Dialect = *body.Dialect
		}
	}
	if row.Name == "" {
		row.Name = id.Name
	}

	list, err := h.Instances.List(r.Context())
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the servers")
		return
	}
	var same *instances.Instance
	for i := range list {
		if list[i].ID == iid {
			same = &list[i]
		}
	}
	fp, _ := h.instanceFingerprint(r.Context())
	user, _ := httpx.User(r.Context())

	if same != nil {
		cur, ok, _ := h.Table.Row(r.Context(), same.Slot)
		if !ok {
			httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such media server")
			return
		}
		newAddr := cur.URL != row.URL && !containsString(cur.FallbackURLs, row.URL)
		newKey := cur.Secret != row.Secret
		if !newAddr && !newKey {
			httpx.WriteError(w, r, http.StatusConflict, CodeLibraryAddressKnown, "the server already has this address")
			return
		}
		if newAddr && !same.Caps.MultiAddress {
			httpx.WriteError(w, r, http.StatusConflict, CodeLibraryNoAddress, "this kind of server takes one address only")
			return
		}
		if newAddr && len(cur.FallbackURLs) >= maxInstanceFallbackCount {
			h.instanceBad(w, r, "fallbackUrls", "invalid")
			return
		}
		slot, newURL, newSecret := same.Slot, row.URL, row.Secret
		var changes []plan.Change
		action := "library.instance.addAddress"
		if newAddr {
			changes = append(changes, plan.Change{Type: "library.instance.addAddress", After: map[string]any{"server": same.Name, "url": newURL}})
		}
		if newKey {
			action = "library.instance.edit"
			changes = append(changes, plan.Change{Type: "library.instance.secret"})
		}
		p := h.Plans.Create(r.Context(), user, plan.Draft{
			Action:      action,
			Changes:     changes,
			Summary:     "Changed the media server " + same.Name,
			Detail:      map[string]any{"server": same.Name, "kind": same.Kind},
			Fingerprint: fp,
			Current:     h.instanceFingerprint,
			Execute: func(ctx context.Context) error {
				cur, ok, err := h.Table.Row(ctx, slot)
				if err != nil || !ok {
					return errors.New("the server is gone")
				}
				if newAddr {
					cur.FallbackURLs = append(cur.FallbackURLs, newURL)
				}
				if newKey {
					cur.Secret = newSecret
				}
				if _, err := h.Table.Save(ctx, cur); err != nil {
					return err
				}
				h.afterInstanceChange(ctx, slot)
				return nil
			},
		})
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": p, "sameServer": same.Name})
		return
	}

	var slot string
	p := h.Plans.Create(r.Context(), user, plan.Draft{
		Action: "library.instance.add",
		Changes: []plan.Change{{Type: "library.instance.add",
			After: map[string]any{"kind": row.Kind, "dialect": row.Dialect, "name": row.Name, "url": row.URL}}},
		Summary:     "Added the media server " + row.Name,
		Detail:      map[string]any{"kind": row.Kind, "name": row.Name},
		Fingerprint: fp,
		Current:     h.instanceFingerprint,
		Execute: func(ctx context.Context) error {
			s, err := h.Table.Save(ctx, row)
			if err != nil {
				return err
			}
			slot = s
			h.afterInstanceChange(ctx, s)
			return nil
		},
		Result: func() any { return map[string]any{"slot": slot} },
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": p})
}

// planInstance previews changing or removing one server.
func (h *LibraryHub) planInstance(w http.ResponseWriter, r *http.Request) {
	row, id, ok := h.rowTarget(w, r)
	if !ok {
		return
	}
	var body libInstanceBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"op": "edit"|"remove", …}`)
		return
	}
	switch body.Op {
	case "edit":
		h.planInstanceEdit(w, r, row, id, body)
	case "remove":
		h.planInstanceRemove(w, r, row, id)
	default:
		h.instanceBad(w, r, "op", "unknown")
	}
}

func (h *LibraryHub) planInstanceEdit(w http.ResponseWriter, r *http.Request, row store.LibraryInstance, id string, body libInstanceBody) {
	if body.Kind != "" && body.Kind != row.Kind {
		h.instanceBad(w, r, "kind", "fixed")
		return
	}
	next := row
	next.FallbackURLs = append([]string(nil), row.FallbackURLs...)
	next.Libraries = append([]string(nil), row.Libraries...)
	if f, ok := body.apply(&next); !ok {
		h.instanceBad(w, r, f, "invalid")
		return
	}
	if body.Name != nil && next.Name == "" {
		h.instanceBad(w, r, "name", "required")
		return
	}
	set := func(field string, before, after any) plan.Change {
		return plan.Change{Type: "library.instance.set",
			Before: map[string]any{"field": field, "value": before}, After: map[string]any{"field": field, "value": after}}
	}
	var changes []plan.Change
	if next.Name != row.Name {
		changes = append(changes, set("name", row.Name, next.Name))
	}
	if next.URL != row.URL {
		changes = append(changes, set("url", row.URL, next.URL))
	}
	if strings.Join(next.FallbackURLs, ",") != strings.Join(row.FallbackURLs, ",") {
		changes = append(changes, set("fallbackUrls", row.FallbackURLs, next.FallbackURLs))
	}
	if next.UserID != row.UserID {
		changes = append(changes, set("userId", row.UserID, next.UserID))
	}
	if next.Dialect != row.Dialect {
		changes = append(changes, set("dialect", row.Dialect, next.Dialect))
	}
	if strings.Join(next.Libraries, ",") != strings.Join(row.Libraries, ",") {
		changes = append(changes, set("libraries", row.Libraries, next.Libraries))
	}
	if next.PlayOnBox != row.PlayOnBox {
		changes = append(changes, set("playOnBox", row.PlayOnBox, next.PlayOnBox))
	}
	// The key is named, never shown.
	if next.Secret != row.Secret {
		changes = append(changes, plan.Change{Type: "library.instance.secret"})
	}
	if len(changes) == 0 {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryNothingToChange, "nothing changes")
		return
	}

	var warnings []status.Problem
	if next.URL != row.URL || next.Secret != row.Secret || next.UserID != row.UserID {
		got, err := h.probe(r.Context(), next)
		switch {
		case errors.Is(err, library.ErrUnauthorized):
			warnings = append(warnings, status.Problem{Code: problemInstanceKey})
		case err != nil:
			warnings = append(warnings, status.Problem{Code: problemInstanceOffline})
		default:
			if iid := library.InstanceID(next.Kind, got.ServerID); id != "" && iid != "" && iid != id {
				warnings = append(warnings, status.Problem{Code: problemInstanceOtherSrv, Params: map[string]any{"name": got.Name}})
			}
		}
	}
	fp, _ := h.instanceFingerprint(r.Context())
	user, _ := httpx.User(r.Context())
	name := next.Name
	if name == "" {
		name = row.Name
	}
	p := h.Plans.Create(r.Context(), user, plan.Draft{
		Action:      "library.instance.edit",
		Changes:     changes,
		Warnings:    warnings,
		Summary:     "Changed the media server " + name,
		Detail:      map[string]any{"kind": row.Kind, "name": name, "fields": changedFields(changes)},
		Fingerprint: fp,
		Current:     h.instanceFingerprint,
		Execute: func(ctx context.Context) error {
			if _, err := h.Table.Save(ctx, next); err != nil {
				return err
			}
			h.afterInstanceChange(ctx, next.Slot)
			return nil
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": p})
}

func changedFields(cs []plan.Change) []string {
	var out []string
	for _, c := range cs {
		if c.Type == "library.instance.secret" {
			out = append(out, "secret")
			continue
		}
		if m, ok := c.After.(map[string]any); ok {
			if f, ok := m["field"].(string); ok {
				out = append(out, f)
			}
		}
	}
	return out
}

func (h *LibraryHub) planInstanceRemove(w http.ResponseWriter, r *http.Request, row store.LibraryInstance, id string) {
	name := row.Name
	if inst, err := h.Instances.Get(r.Context(), row.Slot); err == nil && inst.Name != "" {
		name = inst.Name
	}
	items := 0
	if id != "" {
		items, _ = h.Index.Count(r.Context(), id)
	}
	favs, links, err := h.Store.LibraryDormant(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the favourites")
		return
	}
	changes := []plan.Change{{Type: "library.instance.remove",
		Before: map[string]any{"name": name, "kind": row.Kind, "items": items}}}
	if favs+links > 0 {
		// What the person made stays and returns with the server.
		changes = append(changes, plan.Change{Type: "library.instance.dormant",
			After: map[string]any{"favourites": favs, "corrections": links}})
	}
	fp, _ := h.instanceFingerprint(r.Context())
	user, _ := httpx.User(r.Context())
	p := h.Plans.Create(r.Context(), user, plan.Draft{
		Action:      "library.instance.remove",
		Changes:     changes,
		Summary:     "Removed the media server " + name,
		Detail:      map[string]any{"kind": row.Kind, "name": name},
		Fingerprint: fp,
		Current:     h.instanceFingerprint,
		Execute: func(ctx context.Context) error {
			if err := h.Table.Remove(ctx, row.Slot); err != nil {
				return err
			}
			if id != "" {
				if err := h.Index.Remove(ctx, id); err != nil {
					return err
				}
			}
			h.Kick()
			return nil
		},
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"plan": p})
}
