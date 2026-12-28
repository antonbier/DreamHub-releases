package hubs

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"net/http"
	"net/url"
	"strconv"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
)

// The cover file next to a recording in the TV Library (docs/PLAN_METADATA_SOURCES.md, S1). It is the
// one picture a box recording can have without a key and without a request to the outside, and the
// person's own: it is used first. Only for a film entry of the box DreamHub runs on that is made of
// exactly one recording (a series' picture is a folder's, an entry of several recordings could belong to
// either), found through the library's own index and checked again when it is served.

// localCovers is what the library needs of the recordings' side: a look at whether a recording has a
// cover file (no read), and the file itself, bounded. Media implements it; a box without file access
// (another box, a server install) does not, and then nothing here happens.
type localCovers interface {
	HasLocalCover(ctx context.Context, recPath string) bool
	LocalCover(ctx context.Context, recPath string) (data []byte, version string, ok bool)
	// LocalCoverPaths: which of the recordings have a cover file of their own (folders read once, no file opened).
	LocalCoverPaths(ctx context.Context, recPaths []string) map[string]bool
}

func (h *LibraryHub) covers() localCovers {
	c, _ := h.Recordings.(localCovers)
	return c
}

// boxCoverRec is the one recording whose cover file may stand for the box entry, or "" when the entry is
// no such film.
func (h *LibraryHub) boxCoverRec(ctx context.Context, row index.Row) string {
	if h.covers() == nil || !index.IsBox(row.Instance) || row.Kind != "film" || row.Instance != h.boxScope(ctx) {
		return ""
	}
	recs, err := h.Index.BoxRecs(ctx, row.Instance, row.Ref)
	if err != nil || len(recs) != 1 {
		return ""
	}
	return recs[0].Path
}

// boxCard is cardOfRow for a row of the index: a film of the box with a cover file of its own advertises
// its picture (the card's key, which the image route resolves).
func (h *LibraryHub) boxCard(ctx context.Context, row index.Row) tvCard {
	c := cardOfRow(row)
	if p := h.boxCoverRec(ctx, row); p != "" && h.covers().HasLocalCover(ctx, p) {
		c.I = c.K
	}
	return c
}

// serveLocalCover answers the TV's picture request for a box entry (k=<instance>:<ref>) with the cover file
// next to its recording, cropped to a poster's shape and scaled to width, from the picture cache once made. It
// reports whether it answered; false lets the caller go on to the TMDB picture.
func (h *LibraryHub) serveLocalCover(w http.ResponseWriter, r *http.Request, row index.Row, width int) bool {
	path := h.boxCoverRec(r.Context(), row)
	if path == "" {
		return false
	}
	return h.serveCoverFile(w, r, path, width)
}

// serveCoverFile answers with the cover file next to the recording at path, cropped to a poster's shape and scaled
// to width, from the picture cache once made; false when there is no such picture.
func (h *LibraryHub) serveCoverFile(w http.ResponseWriter, r *http.Request, path string, width int) bool {
	data, version, ok := h.covers().LocalCover(r.Context(), path)
	if !ok {
		return false
	}
	height := width * 3 / 2
	size := "w" + strconv.Itoa(width)
	// Named by the file and its version: a replaced cover is another picture; nothing here says whose it is.
	sum := sha1.Sum([]byte("local\x00" + path + "\x00" + version + "\x00" + strconv.Itoa(width)))
	key := "/local/" + hex.EncodeToString(sum[:]) + ".img"
	if h.Images != nil {
		if b, _, ok := h.Images.Get(size, key); ok {
			writeImage(w, b, "image/jpeg")
			return true
		}
	}
	out, ok := squareFit(data, width, height)
	if !ok {
		return false
	}
	if h.Images != nil {
		h.Images.Put(size, key, out)
	}
	writeImage(w, out, "image/jpeg")
	return true
}

// recordingCoverURL is the picture address the TV's Recordings page gets for one recording (its own cover file).
func recordingCoverURL(recPath string) string {
	return "/api/v1/library/image?rc=" + url.QueryEscape(recPath) + "&w=240&fit=cover"
}

// serveRecordingCover answers the TV's request for one recording's picture (rc=<path>): only a recording the
// library's index knows, of the box DreamHub runs on, and only its own cover file.
func (h *LibraryHub) serveRecordingCover(w http.ResponseWriter, r *http.Request, recPath string, width int) {
	scope := h.boxScope(r.Context())
	if h.covers() == nil || scope == "" || !h.Index.BoxKnows(r.Context(), scope, recPath) || !h.serveCoverFile(w, r, recPath, width) {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such picture")
	}
}
