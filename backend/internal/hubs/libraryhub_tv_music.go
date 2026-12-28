package hubs

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/instances"
)

// Music on the TV (N12, docs/PLAN_TV.md stage 7): the albums of the media
// servers' music libraries and the songs of one album, as codes and numbers
// like the rest of the compact TV view. A song plays through `tv/play` with its
// key (the box's player, the observer reports as for a film). Read-only.
// A server that is off, refuses the key or has no music library adds nothing
// and is named in `off`; the music of the others is still listed.

const (
	tvMusicPage  = 40  // albums a page
	tvMusicLimit = 500 // songs of one album
)

// tvAlbum is one album of the list. K is "<instance>:<ref>" (ask tv/music/{K}),
// I a picture (ask it with a plain GET, 240 wide).
type tvAlbum struct {
	K string `json:"k"`
	T string `json:"t"`
	A string `json:"a,omitempty"` // artist
	Y int    `json:"y,omitempty"`
	N int    `json:"n,omitempty"` // songs
	I string `json:"i,omitempty"`
	S string `json:"s"` // source letter
}

// tvTrack is one song. K plays with POST tv/play; D is seconds.
type tvTrack struct {
	K string `json:"k"`
	T string `json:"t"`
	A string `json:"a,omitempty"`
	N int    `json:"n"`
	D int    `json:"d,omitempty"`
}

// musicServers are the online servers whose
// driver can list music, in a fixed order.
func (h *LibraryHub) musicServers(ctx context.Context) ([]instances.Instance, error) {
	list, err := h.Instances.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []instances.Instance
	for _, i := range list {
		if i.Pending {
			continue
		}
		if _, ok := h.Instances.Drivers[i.Kind].(library.Music); ok {
			out = append(out, i)
		}
	}
	return out, nil
}

func albumCover(inst instances.Instance, ref string) string {
	if ref == "" {
		return ""
	}
	return "/api/v1/library/image?w=240&kind=poster&instance=" + url.QueryEscape(inst.ID) + "&ref=" + url.QueryEscape(ref)
}

// tvMusic answers `GET /library/tv/music?after=`: `{v, items[tvAlbum], next,
// off[source letters], servers}`. `after` is "<server index>|<driver cursor>".
func (h *LibraryHub) tvMusic(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	servers, err := h.musicServers(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return
	}
	idx, cur := 0, ""
	if after := r.URL.Query().Get("after"); after != "" {
		a, b, ok := strings.Cut(after, "|")
		n, e := strconv.Atoi(a)
		if !ok || e != nil || n < 0 {
			httpx.WriteError(w, r, http.StatusBadRequest, CodeLibraryBadQuery, "the page cursor is not valid")
			return
		}
		idx, cur = n, b
	}
	items := []tvAlbum{}
	off := []string{}
	next := ""
	// Fill the page from the server at idx; a server that gives nothing is
	// skipped, so an empty or off first server does not hide the next one.
	for ; idx < len(servers) && len(items) == 0; idx, cur = idx+1, "" {
		inst := servers[idx]
		next = ""
		var albums []library.Album
		var nx string
		err := fetchMusic(ctx, h, inst, func(fctx context.Context, d library.Driver, c library.Conn) error {
			var e error
			albums, nx, e = d.(library.Music).Albums(fctx, c, cur, tvMusicPage)
			return e
		})
		if err != nil {
			off = append(off, sourceLetter(inst.ID))
			if h.Logger != nil { // the page only says "source off": the log says why
				h.Logger.Info("library: music albums not read", "instance", inst.ID, "err", err)
			}
			continue
		}
		for _, a := range albums {
			items = append(items, tvAlbum{K: inst.ID + ":" + a.Ref, T: a.Title, A: a.Artist, Y: a.Year, N: a.Tracks,
				I: albumCover(inst, a.Cover), S: sourceLetter(inst.ID)})
		}
		switch {
		case nx != "":
			next = strconv.Itoa(idx) + "|" + nx
		case idx+1 < len(servers):
			next = strconv.Itoa(idx+1) + "|"
		}
		if len(items) > 0 {
			break
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "items": items, "next": next, "off": off, "servers": len(servers)})
}

func fetchMusic(ctx context.Context, h *LibraryHub, inst instances.Instance, f func(context.Context, library.Driver, library.Conn) error) error {
	_, err := fetch(ctx, h, inst, func(fctx context.Context, d library.Driver, c library.Conn) (struct{}, error) {
		return struct{}{}, f(fctx, d, c)
	})
	return err
}

// tvMusicAlbum answers `GET /library/tv/music/{key}`: `{v, k, items[tvTrack], off}`;
// `off` is true when the server did not answer (the plugin says *source off*).
func (h *LibraryHub) tvMusicAlbum(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	instance, ref, ok := splitKey(key)
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such album")
		return
	}
	inst, found, err := h.Instances.ByID(r.Context(), instance)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read settings")
		return
	}
	if _, can := h.Instances.Drivers[inst.Kind].(library.Music); !found || !can {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such album")
		return
	}
	var tracks []library.Track
	err = fetchMusic(r.Context(), h, inst, func(fctx context.Context, d library.Driver, c library.Conn) error {
		var e error
		tracks, e = d.(library.Music).Tracks(fctx, c, ref)
		return e
	})
	switch {
	case errors.Is(err, library.ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such album")
		return
	case err != nil:
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "k": key, "items": []tvTrack{}, "off": true})
		return
	}
	if len(tracks) > tvMusicLimit {
		tracks = tracks[:tvMusicLimit]
	}
	items := make([]tvTrack, 0, len(tracks))
	for i, t := range tracks {
		n := t.Index
		if n <= 0 {
			n = i + 1
		}
		items = append(items, tvTrack{K: inst.ID + ":" + t.Ref, T: t.Title, A: t.Artist, N: n, D: int(t.Duration / int64(time.Second/time.Millisecond))})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "k": key, "items": items, "off": false})
}
