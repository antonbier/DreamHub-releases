package hubs

import (
	"net/http"
	"path"
	"regexp"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
)

// tvRecInfoAnswer is what the folder view's INFO and side panel show for one recording of this box.
type tvRecInfoAnswer struct {
	V  int    `json:"v"`
	K  string `json:"k"`
	T  string `json:"t"`
	Ts int64  `json:"ts,omitempty"`
	// D is the guide text the box recorded with the programme (empty when the index has none).
	D string `json:"d,omitempty"`
	// M is the length in minutes (0 = unknown).
	M int `json:"m,omitempty"`
	// E is the episode label ("S2E5").
	E string `json:"e,omitempty"`
	// Y, G and R are facts of a matched film only (never of an episode, whose series has its own year, genres and rating):
	// the matched year, the genres (DreamMediaInfo's, else the genre of the guide line "Genre, Country Year") and the rating
	// 0-10 DreamMediaInfo saved for exactly that film. Absent = not known. There is no channel: the index does not keep one.
	Y int      `json:"y,omitempty"`
	G []string `json:"g,omitempty"`
	R float64  `json:"r,omitempty"`
}

// factsLine is a guide line "Genre, Country Year", optionally in brackets.
var factsLine = regexp.MustCompile(`^\(?([\p{L}][^,.()]{0,60}),\s*[\p{L}][\p{L} ./-]{1,30}\s(?:19|20)\d\d\)?$`)

// guideGenre is the genre of the guide text's facts line ("" = none). The title some channels glue in front of it is dropped.
func guideGenre(text, title string) string {
	text = strings.NewReplacer(`\n`, "\n", "\u008a", "\n").Replace(strings.TrimSpace(text))
	if title != "" && strings.HasPrefix(text, title) && len(text) > len(title) {
		text = strings.TrimSpace(text[len(title):])
	}
	for _, l := range strings.Split(text, "\n") {
		if m := factsLine.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			return strings.TrimSpace(m[1])
		}
	}
	return ""
}

// tvRecInfo answers GET /library/tv/recinfo?k=<key of one recording>: the details of exactly that file, never of the film or series
// entry it belongs to (two episodes have two answers). A file the index does not know answers with its name only.
func (h *LibraryHub) tvRecInfo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope := h.boxScope(ctx)
	inst, ref, ok := splitKey(r.URL.Query().Get("k"))
	if !ok || scope == "" || inst != scope || h.Index == nil {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such recording")
		return
	}
	entry, recPath := splitBoxRef(ref)
	out := tvRecInfoAnswer{V: tvVersion, K: r.URL.Query().Get("k")}
	switch {
	case recPath == "":
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such recording")
		return
	case entry == tvFileEntry:
		clean, _, status, msg := h.folderFile(ctx, recPath)
		if status != 0 {
			httpx.WriteError(w, r, status, CodeLibraryNotFound, msg)
			return
		}
		out.T = strings.TrimSuffix(path.Base(clean), path.Ext(clean))
	case entry == tvUnmatchedEntry:
		lefts, err := h.Index.BoxLefts(ctx, scope, "")
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
			return
		}
		found := false
		for _, l := range lefts {
			if l.Path == recPath {
				out.T, out.Ts, found = l.Title, l.Time, true
			}
		}
		if !found {
			httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such recording")
			return
		}
	default:
		recs, err := h.Index.BoxRecs(ctx, scope, entry)
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
			return
		}
		var rec *index.BoxRec
		for i := range recs {
			if recs[i].Path == recPath {
				rec = &recs[i]
			}
		}
		if rec == nil {
			httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such recording")
			return
		}
		out.T, out.Ts, out.D, out.E = rec.Title, rec.Time, strings.TrimSpace(rec.Text), tvBoxEpisodeLabel(*rec)
		// The film's own facts, from the index and the plugin's saved file only (nothing is asked online per cursor move).
		if row, ok, err := h.Index.Get(ctx, scope, entry); err == nil && ok && row.Kind == "film" {
			out.Y = row.Year
			if e, ok := h.Plugin.Entry(ctx, scope, "film", row.Title, row.Year); ok {
				out.G, out.R = e.Genres, e.Rating
				if out.D == "" {
					out.D = strings.TrimSpace(e.Overview)
				}
			}
			if len(out.G) == 0 {
				if g := guideGenre(rec.Text, rec.Title); g != "" {
					out.G = []string{g}
				}
			}
		}
		if rec.Length > 0 {
			out.M = int(rec.Length / 60)
		} else {
			out.M = int(rec.Duration / 60)
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
