package hubs

import (
	"context"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
)

// LibraryRecordings gives the box's recordings to the library (L3e): every
// recording below the recording folders when DreamHub runs on the box (the
// index of media_index.go), else the top folder WebControl lists, which is
// what a remote box and the mock offer. The title is the .ts.meta title; the
// guide text is what the box saved with the recording.
func (h *Media) LibraryRecordings(ctx context.Context) ([]boxmatch.Recording, bool) {
	if entries, ok := h.recordingIndex(ctx); ok {
		out := make([]boxmatch.Recording, 0, len(entries))
		rates := map[string][]float64{} // series folder -> bytes per second of the recordings whose length is known
		for _, e := range entries {
			if !isRecording(e.Path) {
				continue
			}
			rec := boxmatch.Recording{Path: e.Path, Folder: e.Folder, Title: e.Title, Text: e.Desc, More: e.More, Short: e.Short, Time: e.Time, Size: e.Size}
			// Where the box's own player stopped (its cut list) and how long
			// the recording is: what was watched on the TV counts as seen.
			if sec, _, ok := h.resumeOf(e.Path); ok {
				rec.Resume = time.Duration(sec * float64(time.Second))
			}
			if l := h.lengthOf(e.Path); l > 0 {
				rec.Length = time.Duration(l * float64(time.Second))
				if e.Size > 0 {
					k := rateGroup(e.Folder)
					rates[k] = append(rates[k], float64(e.Size)/l)
				}
			}
			out = append(out, rec)
		}
		// An imported recording has no access-point list, so no length: it is
		// estimated from its size and the usual data rate of the other
		// recordings of the same series (the median). Without such a sibling
		// the length stays unknown and nothing is claimed about it.
		for i := range out {
			r := &out[i]
			if r.Resume <= 0 || r.Length > 0 || r.Size <= 0 {
				continue
			}
			if rate := median(rates[rateGroup(r.Folder)]); rate > 0 {
				r.Length = time.Duration(float64(r.Size) / rate * float64(time.Second))
			}
		}
		return out, true
	}
	if h.WC == nil {
		return nil, false
	}
	movies, err := h.WC.MovieList(ctx)
	if err != nil {
		return nil, false
	}
	out := make([]boxmatch.Recording, 0, len(movies))
	for _, m := range movies {
		if !isRecording(m.Filename) {
			continue
		}
		rec := boxmatch.Recording{Path: m.Filename, Folder: path.Dir(path.Clean(m.Filename)) + "/", Title: m.Title,
			Text: strings.TrimSpace(m.Description), More: strings.TrimSpace(m.DescriptionExt), Time: int64(m.Time), Size: int64(m.FileSize)}
		if d, ok := parseMovieLength(m.Length); ok {
			rec.Duration = d
		}
		out = append(out, rec)
	}
	return out, true
}

// seasonDir matches a folder "Season 3/" (or "Staffel 3/") under a series' own folder.
var seasonDir = regexp.MustCompile(`(?i)/(season|staffel) ?\d+/?$`)

// rateGroup is the folder a series' recordings share: the folder itself,
// without a season folder below it.
func rateGroup(folder string) string {
	return seasonDir.ReplaceAllString(folder, "/")
}

// median of the values; 0 when there are none.
func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	c := append([]float64(nil), v...)
	sort.Float64s(c)
	return c[len(c)/2]
}
