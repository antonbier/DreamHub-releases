package extdecl

import (
	"context"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"net/url"
	"strings"
)

// Describe turns a manifest into the plain lists the create and change plans
// show (hosts, secrets, what is read, what can be sent, what is received).
// It is data for the UI, never JSON to read: no header values, no bodies, no
// secret values - only names and the places a request goes to. Texts that
// come from the manifest are literal and untrusted: the UI prints them as
// plain text.
func Describe(m Manifest) map[string]any {
	srcs := make([]map[string]any, 0, len(m.Sources))
	for _, s := range m.Sources {
		d := map[string]any{"id": s.ID, "every": s.Every}
		switch {
		case s.HTTP != nil:
			d["kind"] = "http"
			if s.Format != "" {
				d["format"] = s.Format
			}
			d["method"] = methodOf(s.HTTP)
			d["host"], d["path"] = hostPath(s.HTTP.URL)
		case s.Capability != nil:
			d["kind"] = "capability"
			d["capability"] = s.Capability.ID
		}
		srcs = append(srcs, d)
	}
	acts := make([]map[string]any, 0, len(m.Actions))
	for _, a := range m.Actions {
		perm := a.Permission
		if perm == "" {
			perm = "control"
		}
		steps := make([]map[string]any, 0, len(a.Steps))
		for _, st := range a.Steps {
			switch {
			case st.HTTP != nil:
				h, p := hostPath(st.HTTP.URL)
				steps = append(steps, map[string]any{"kind": "http", "method": methodOf(st.HTTP), "host": h, "path": p})
			case st.WOL != nil:
				steps = append(steps, map[string]any{"kind": "wol", "mac": st.WOL.MAC, "broadcast": st.WOL.Broadcast})
			case st.Wait > 0:
				steps = append(steps, map[string]any{"kind": "wait", "seconds": st.Wait})
			default:
				steps = append(steps, map[string]any{"kind": "notify", "text": st.Notify})
			}
		}
		acts = append(acts, map[string]any{"id": a.ID, "title": a.Title, "permission": perm, "safeToAutomate": a.SafeToAutomate, "steps": steps})
	}
	evs := make([]map[string]any, 0, len(m.Events))
	for _, e := range m.Events {
		ev := map[string]any{"id": e.ID, "source": e.When.Source, "field": e.When.Field}
		// When the event fires: a value it must become, or a level it must
		// cross. Without it a changed threshold looked like no change at all
		// (review finding F-041).
		switch {
		case e.When.Above != nil:
			ev["when"], ev["value"] = "above", *e.When.Above
		case e.When.Below != nil:
			ev["when"], ev["value"] = "below", *e.When.Below
		default:
			ev["when"], ev["value"] = "becomes", e.When.Becomes
		}
		if e.Debounce > 0 {
			ev["debounce"] = e.Debounce
		}
		evs = append(evs, ev)
	}
	out := map[string]any{
		"id": m.ID, "name": m.Name, "description": m.Description,
		"hosts": nonNil(m.Hosts), "internet": m.Internet, "selfSigned": m.AcceptSelfSigned,
		"secrets": nonNil(m.Secrets), "sources": srcs, "actions": acts, "events": evs,
		"widgets": len(m.Widgets),
	}
	if m.TV != nil {
		out["tv"] = map[string]any{"block": m.TV.Block, "source": m.TV.Source, "title": m.TV.Title["en"]}
	}
	if m.Webhook != nil {
		out["webhook"] = map[string]any{"event": m.Webhook.Event, "params": nonNil(m.Webhook.Params)}
	}
	return out
}

func nonNil(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

func methodOf(r *HTTPRequest) string {
	if r.Method == "" {
		return "GET"
	}
	return r.Method
}

func hostPath(raw string) (host, path string) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", ""
	}
	path = u.EscapedPath()
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	return strings.ToLower(u.Host), path
}

// Cards returns the card of every extension, for the Extensions tab. Each
// card takes the Watch lease, so what is shown stays fresh while the page
// asks again. A card that cannot be built is left out. viewer filters what
// the viewer may not read (see CardFor).
func (p *Poller) Cards(ctx context.Context, viewer perm.Set) ([]Card, error) {
	rows, err := p.Service.Store.DeclExts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Card, 0, len(rows))
	for _, r := range rows {
		c, err := p.CardFor(ctx, r.ID, viewer)
		if err != nil {
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

// SecretsFor returns a probe's secret source for a manifest that may replace
// stored extension old: values are used only when the change adds no host
// and does not switch on internet or self-signed access, so a probe never
// sends a stored secret somewhere the person has not yet confirmed. A new
// manifest (no old one) gets no secrets.
func (s *Service) SecretsFor(old *Manifest, next Manifest) SecretFunc {
	if old == nil || old.ID != next.ID {
		return nil
	}
	r := Widening(*old, next)
	if len(r.Hosts) > 0 || r.Internet || r.SelfSigned {
		return nil
	}
	return func(ctx context.Context, name string) (string, error) { return s.Secret(ctx, next.ID, name) }
}

// Canonical returns the stored form of a manifest (what Create would write).
func (s *Service) Canonical(raw []byte) (Manifest, string, error) { return s.check(raw) }
