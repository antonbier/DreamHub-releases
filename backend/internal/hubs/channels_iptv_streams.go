package hubs

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/iptvprovider"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// "My streams" (docs/PLAN_CHANNEL_LIST.md, B3): one stream made by hand under
// IPTV, with a name, an address, a group and, in "Advanced", the type (4097 or
// 1) and the guide taken from a channel of the box. The streams are kept as a
// list of their own (source kind "streams") that works like any source; the
// identity part of the reference is written next to each entry, so a bouquet
// made from it carries exactly the reference the form showed.

const (
	streamsMax       = 500
	streamsNameMax   = 100
	streamsGroupMax  = 60
	streamsSourceMax = providerNameMax
)

// IPTVStreamResult is what adding a stream answers.
type iptvStreamResult struct {
	Provider  iptvProviderView `json:"provider"`
	Reference string           `json:"reference"`         // what the bouquet entry will carry, with the name
	Check     string           `json:"check"`             // the one address check: iptv.Probe*
	Streams   int              `json:"streams"`           // in My streams now
	Created   bool             `json:"created,omitempty"` // the source was made by this call
}

// streamsLine writes one entry of the list. Quotes in an attribute would end
// it early, so they are dropped; the name follows the comma as it is.
// streamsMu serializes the read-check-save of My streams (F-046).
var streamsMu sync.Mutex

func streamsLine(name, group, ident, address string) string {
	q := func(s string) string { return strings.ReplaceAll(s, `"`, "") }
	return fmt.Sprintf("#EXTINF:-1 group-title=\"%s\" dh-ident=\"%s\",%s\n%s\n", q(group), q(ident), name, address)
}

func (h *Channels) addIPTVStream(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Source string `json:"source"` // the name My streams is made with
		Name   string `json:"name"`
		URL    string `json:"url"`
		Group  string `json:"group"`
		Type   int    `json:"type"`  // 4097 (default) or 1
		Guide  string `json:"guide"` // the reference of a DVB channel of the box
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_body", `expected {"name","url","group"?,"type"?,"guide"?}`)
		return
	}
	if body.Type == 0 {
		body.Type = iptv.TypeStream
	}
	name := iptv.CleanText(body.Name)
	group := iptv.CleanText(body.Group)
	address := strings.TrimSpace(body.URL)
	errs := map[string]httpx.FieldError{}
	if name == "" || utf8.RuneCountInString(name) > streamsNameMax {
		errs["name"] = httpx.FieldError{Code: "invalid"}
	}
	if utf8.RuneCountInString(group) > streamsGroupMax {
		errs["group"] = httpx.FieldError{Code: "invalid"}
	}
	switch iptv.CheckStreamURL(address) {
	case "":
	case "scheme":
		errs["url"] = httpx.FieldError{Code: "scheme"}
	default:
		errs["url"] = httpx.FieldError{Code: "invalid"}
	}
	if body.Type != iptv.TypeStream && body.Type != iptv.TypePlain {
		errs["type"] = httpx.FieldError{Code: "invalid"}
	}
	if len(errs) > 0 {
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was saved", errs)
		return
	}
	ctx := r.Context()
	// The guide must be a DVB channel this box has.
	guide := ""
	if g := strings.TrimSpace(body.Guide); g != "" {
		_, byKey, err := h.twinServices(ctx)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not reach WebControl")
			return
		}
		svc, known := byKey[channelKey(g)]
		if !known {
			httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was saved", map[string]httpx.FieldError{"guide": {Code: "not_found"}})
			return
		}
		guide = svc.ref
	}
	ident, ok := iptv.StreamIdent(body.Type, guide)
	if !ok {
		httpx.WriteErrorDetails(w, r, http.StatusBadRequest, "validation_failed", "nothing was saved", map[string]httpx.FieldError{"guide": {Code: "invalid"}})
		return
	}

	// My streams: the one source of this kind, made on the first stream. Two
	// adds must not both build their list from the same earlier one, so the
	// read, the checks and the save of the list run under one lock; the probe
	// of the address, which takes a while, runs between two passes of the
	// checks (review finding F-046).
	current := func() (src store.IPTVProvider, text string, created bool, ok bool) {
		list, err := h.Store.IPTVProviders(ctx)
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the providers")
			return src, "", false, false
		}
		created = true
		for _, p := range list {
			if p.Kind == iptvprovider.KindStreams {
				if src, err = h.Store.IPTVProvider(ctx, p.ID); err != nil {
					httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the provider")
					return src, "", false, false
				}
				created = false
				break
			}
		}
		if created {
			src = store.IPTVProvider{Kind: iptvprovider.KindStreams, Name: providerName(body.Source, ""), DisplayURL: ""}
			if src.Name == "" {
				src.Name = "My streams"
			}
			text = "#EXTM3U\n"
		} else {
			prov, err := iptvprovider.FromRecord(nil, src.Kind, src.Config)
			if err != nil {
				httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the provider")
				return src, "", false, false
			}
			pl, err := prov.(*iptvprovider.File).Read(ctx)
			if err != nil {
				httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the provider")
				return src, "", false, false
			}
			if len(pl.Entries) >= streamsMax {
				httpx.WriteErrorDetails(w, r, http.StatusConflict, "iptv_streams_full", "My streams holds as many streams as it can", nil)
				return src, "", false, false
			}
			for _, e := range pl.Entries {
				if sameAddress(e.URL, address) {
					httpx.WriteError(w, r, http.StatusConflict, CodeIPTVProviderExists, "this address is already in My streams")
					return src, "", false, false
				}
			}
			text = strings.TrimRight(iptvprovider.FileBody(src.Config), "\n") + "\n"
		}
		return src, text, created, true
	}
	streamsMu.Lock()
	_, _, _, ok = current()
	streamsMu.Unlock()
	if !ok {
		return
	}

	// The one check of the address: an http(s) address is asked for its first
	// kilobyte; rtsp, rtmp and udp are not tried. A dead address is no reason
	// not to keep the stream (a camera may be off); the answer is reported.
	check := h.fetcher().Probe(ctx, address).Kind

	streamsMu.Lock()
	defer streamsMu.Unlock()
	src, text, created, ok := current()
	if !ok {
		return
	}

	text += streamsLine(name, group, ident, address)
	src.Config = iptvprovider.FileConfig([]byte(text))
	if created {
		id, err := h.Store.SaveIPTVProvider(ctx, src)
		if err != nil {
			slog.Warn("could not save My streams", "err", err)
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the stream")
			return
		}
		src.ID = id
	} else if err := h.Store.UpdateIPTVProvider(ctx, src, ""); err != nil {
		slog.Warn("could not save My streams", "err", err)
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not save the stream")
		return
	}
	ref, _ := iptv.StreamRef(body.Type, guide, address, name)
	pl, _ := iptv.Parse(strings.NewReader(text))
	view := viewStoredProvider(src, false)
	view.Channels = len(pl.Entries)
	httpx.WriteJSON(w, http.StatusCreated, iptvStreamResult{Provider: view, Reference: ref, Check: check, Streams: len(pl.Entries), Created: created})
}
