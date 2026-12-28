package hubs

import (
	"context"
	"errors"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/tv"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// Box recordings on the TV (N2, docs/PLAN_TV.md): a recognised recording is a
// card with the source `B`, its page lists the recordings and PLAY starts the
// file in the box's own movie player. The player keeps the position in its cut
// list by itself, so the observer's reports have no server to tell; only the
// end writes the household's "seen" mark (the same note the web keeps).
//
// Keys: the entry is "box-<id>:<ref>", one recording of it
// "box-<id>:<ref>#<path>" (the path is checked against the index).

// tvBoxKey is the key of one recording of a box entry.
func tvBoxKey(inst, ref, recPath string) string { return inst + ":" + ref + "#" + recPath }

// splitBoxRef separates the entry's ref from a recording's path ("" = the entry).
func splitBoxRef(ref string) (entry, recPath string) {
	entry, recPath, _ = strings.Cut(ref, "#")
	return entry, recPath
}

// tvBoxState is the state of one recording as the TV shows it: 0 not seen,
// 1 started (with the percentage), 2 seen.
func tvBoxState(rec index.BoxRec, marks map[string]bool) (state, pct int) {
	seen, started := boxState(rec, marks)
	switch {
	case seen:
		return 2, 0
	case started > 0:
		if rec.Length > 0 {
			return 1, int(min(started*100/rec.Length, 99))
		}
		return 1, 0
	}
	return 0, 0
}

// tvBoxRecs reads the recordings of a box entry with the person's marks.
func (h *LibraryHub) tvBoxRecs(ctx context.Context, inst, ref string) ([]index.BoxRec, map[string]bool, error) {
	recs, err := h.Index.BoxRecs(ctx, inst, ref)
	if err != nil {
		return nil, nil, err
	}
	var marks map[string]bool
	if h.Store != nil {
		marks, _ = h.Store.BoxSeen(ctx, inst)
	}
	return recs, marks, nil
}

// tvBoxDetails gives the page of a recording the text and rating a plugin on the box saved for it (DreamMediaInfo,
// no key, nothing outside) and else the ones TMDB has, when TMDB is set up: without a server's metadata the page
// would be only its minutes. It is only asked once a title is opened, and for 3 seconds.
func (h *LibraryHub) tvBoxDetails(ctx context.Context, d *tvDetail, row index.Row) {
	kind0 := "film"
	if row.Kind == "series" {
		kind0 = "series"
	}
	// What a plugin on this receiver saved comes first: no request outside, no key.
	if ov, rt := h.Plugin.Detail(ctx, row.Instance, kind0, row.Title, row.Year); ov != "" || rt > 0 {
		d.D, d.R = ov, rt
		return
	}
	dl, ok := h.BoxLookup.(interface {
		Detail(ctx context.Context, kind, title string, year int) (string, float64)
	})
	if !ok {
		return
	}
	dctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	kind := "film"
	if row.Kind == "series" {
		kind = "series"
	}
	if ov, rt := dl.Detail(dctx, kind, row.Title, row.Year); ov != "" || rt > 0 {
		d.D, d.R = ov, rt
	}
}

// tvBoxGuideText is the programme text (the guide's description) of the newest recording that has one.
func tvBoxGuideText(recs []index.BoxRec) string {
	for _, r := range recs { // newest first
		if t := strings.TrimSpace(r.Text); t != "" {
			return t
		}
	}
	return ""
}

func tvBoxEpisodeLabel(r index.BoxRec) string {
	switch {
	case r.Season > 0 && r.Episode > 0:
		return "S" + strconv.Itoa(r.Season) + "E" + strconv.Itoa(r.Episode)
	case r.Episode > 0:
		return "E" + strconv.Itoa(r.Episode)
	}
	return ""
}

// tvBoxTitle answers the page of a box entry. A film has no episodes (play
// takes the entry's key: the newest recording, or the one left part-way); a
// series lists its recordings as episodes, season 0 holds those the guide
// text names no season for.
func (h *LibraryHub) tvBoxTitle(w http.ResponseWriter, r *http.Request, inst, ref string) {
	ctx := r.Context()
	row, ok, err := h.Index.Get(ctx, inst, ref)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	if !ok || inst != h.boxScope(ctx) {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such title")
		return
	}
	recs, marks, err := h.tvBoxRecs(ctx, inst, ref)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	c := h.boxCard(ctx, row)
	src := tvSource{S: "B", Name: h.tvBoxName(ctx), K: inst + ":" + ref, On: true}
	for _, rec := range recs {
		src.Z += rec.Size
	}
	d := tvDetail{tvCard: c, V: tvVersion, Bd: row.Backdrop != "", Src: append([]tvSource{src}, h.tvMoreSources(ctx, inst, ref)...)}
	tvBoxFirst(d.Src)
	h.tvBoxDetails(ctx, &d, row)
	if d.D == "" {
		d.D = tvBoxGuideText(recs) // no TMDB text: the guide text the box recorded with the programme is better than nothing
	}
	if row.Kind != "series" {
		if len(recs) > 0 {
			d.W, d.P = tvBoxState(pickRec(recs, marks), marks)
			if l := recs[0].Length; l > 0 {
				d.M = int(l / 60)
			} else {
				d.M = int(recs[0].Duration / 60)
			}
		}
		httpx.WriteJSON(w, http.StatusOK, d)
		return
	}
	seasons := map[int][]index.BoxRec{}
	for _, rec := range recs {
		seasons[rec.Season] = append(seasons[rec.Season], rec)
	}
	nums := make([]int, 0, len(seasons))
	for n := range seasons {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	want := -1
	if q := r.URL.Query().Get("season"); q != "" {
		n, err := strconv.Atoi(q)
		if err != nil || n < 0 {
			httpx.WriteError(w, r, http.StatusBadRequest, "invalid_season", "season is a number")
			return
		}
		want = n
	}
	pick, seasonState := nums, map[int]int{}
	for _, n := range nums {
		all, any := true, false
		for _, rec := range seasons[n] {
			s, _ := tvBoxState(rec, marks)
			all = all && s == 2
			any = any || s > 0
		}
		switch {
		case all:
			seasonState[n] = 2
		case any:
			seasonState[n] = 1
		}
		d.Se = append(d.Se, tvSeason{N: n, K: inst + ":" + ref, W: seasonState[n], C: len(seasons[n])})
	}
	if len(pick) == 0 {
		httpx.WriteJSON(w, http.StatusOK, d)
		return
	}
	chosen := nums[0]
	found := false
	for _, n := range nums {
		if want >= 0 && n == want {
			chosen, found = n, true
			break
		}
	}
	if !found && want < 0 {
		for _, n := range nums {
			if seasonState[n] != 2 {
				chosen = n
				break
			}
		}
	}
	all := r.URL.Query().Get("season") == "all"
	var eps []index.BoxRec
	if all {
		for _, n := range nums {
			eps = append(eps, tvBoxSorted(seasons[n])...)
		}
	} else {
		eps = tvBoxSorted(seasons[chosen])
	}
	d.Sn = chosen
	offset, _ := strconv.Atoi(r.URL.Query().Get("after"))
	wantState, filtered := map[string]int{"unseen": 0, "started": 1, "watched": 2}[r.URL.Query().Get("state")]
	if !all {
		filtered = false // a season is filtered on the TV; only the all-seasons list asks the backend to
	}
	for i := max(0, offset); i < len(eps); i++ {
		rec := eps[i]
		state, pct := tvBoxState(rec, marks)
		if filtered && state != wantState {
			continue
		}
		if len(d.Ep) == tvAllPage {
			d.Next = strconv.Itoa(i)
			break
		}
		title := tvBoxEpisodeTitle(row.Title, rec.Title)
		d.Ep = append(d.Ep, tvEpisode{N: tvBoxEpisodeLabel(rec), T: title, W: state, Src: "B",
			K: tvBoxKey(inst, ref, rec.Path), P: pct, M: int(max(rec.Length, rec.Duration) / 60), D: tvBoxEpisodeText(title, rec.Title, rec.Text)})
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

// tvBoxSorted is a season's recordings by episode, then by time.
func tvBoxSorted(in []index.BoxRec) []index.BoxRec {
	eps := append([]index.BoxRec(nil), in...)
	sort.SliceStable(eps, func(a, b int) bool {
		if eps[a].Episode != eps[b].Episode {
			return eps[a].Episode < eps[b].Episode
		}
		return eps[a].Time < eps[b].Time
	})
	return eps
}

// tvCutShow removes the show's title from the front of a recording's name, whatever the punctuation:
// "Law & Order: Special Victims Unit" matches "Law & Order Special Victims Unit - S01E01 - Lohntag".
func tvCutShow(show, name string) (string, bool) {
	sr, nr := []rune(show), []rune(name)
	i, j := 0, 0
	isKey := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	for {
		for i < len(sr) && !isKey(sr[i]) {
			i++
		}
		if i == len(sr) {
			break
		}
		for j < len(nr) && !isKey(nr[j]) {
			j++
		}
		if j == len(nr) || unicode.ToLower(sr[i]) != unicode.ToLower(nr[j]) {
			return name, false
		}
		i, j = i+1, j+1
	}
	if j == 0 || j >= len(nr) {
		return name, false
	}
	return string(nr[j:]), true
}

var tvBoxEpToken = regexp.MustCompile(`^(?i:s\d{1,3}\s?e\d{1,5}|e\d{1,5}|\d{1,3}x\d{1,5})\s*[-–:.]?\s*`)

// tvBoxEpisodeTitle is what a recording's name says about the episode: the show's title in front and a season/episode
// code (S00E8604) are not repeated on a series page that already names both. The whole name stays when nothing is left.
func tvBoxEpisodeTitle(show, name string) string {
	rest := strings.TrimSpace(name)
	if after, ok := tvCutShow(show, rest); ok {
		rest = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(after), "-–:. "))
	}
	if t := strings.TrimSpace(tvBoxEpToken.ReplaceAllString(rest, "")); t != "" {
		rest = t
	}
	if rest == "" {
		return name
	}
	return rest
}

// tvBoxEpisodeText is the guide text of a recording, left out when it only repeats the name (the box often
// stores "S00E8604 - Auf Herz und Nieren" as the short text).
func tvBoxEpisodeText(title, name, text string) string {
	t := strings.TrimSpace(text)
	if t == "" || len(t) > len(name)+16 {
		return text
	}
	if strings.Contains(strings.ToLower(t), strings.ToLower(title)) {
		return ""
	}
	return text
}

// pickRec is the recording an entry's key plays: the one left part-way, else
// the newest (recs come newest first).
func pickRec(recs []index.BoxRec, marks map[string]bool) index.BoxRec {
	for _, rec := range recs {
		if _, started := boxState(rec, marks); started > 0 {
			return rec
		}
	}
	return recs[0]
}

// tvPlayBox starts a box recording in the box's movie player. start (ms) is
// nil to resume where the box's player stopped, 0 for the beginning.
func (h *LibraryHub) tvPlayBox(w http.ResponseWriter, r *http.Request, inst, ref string, start *int64) {
	ctx := r.Context()
	if h.WC == nil || inst != h.boxScope(ctx) {
		httpx.WriteError(w, r, http.StatusConflict, CodeLibraryPlayUnavailable, "playing a recording needs DreamHub on the box")
		return
	}
	entry, recPath := splitBoxRef(ref)
	var recs []index.BoxRec
	var marks map[string]bool
	var err error
	if entry == tvFileEntry { // a file of the folder view the index does not know: checked now, plays from its own path
		clean, _, status, msg := h.folderFile(ctx, recPath)
		if status != 0 {
			httpx.WriteError(w, r, status, CodeLibraryNotFound, msg)
			return
		}
		recPath = clean
		recs = []index.BoxRec{{Path: clean, Title: strings.TrimSuffix(path.Base(clean), path.Ext(clean))}}
		if h.Store != nil {
			marks, _ = h.Store.BoxSeen(ctx, inst)
		}
	} else {
		recs, marks, err = h.tvBoxRecs(ctx, inst, entry)
	}
	if err == nil && entry == tvUnmatchedEntry { // a recording in no entry: it plays from its own path
		recs, err = h.unmatchedRecs(ctx, inst, recPath), nil
		if h.Store != nil {
			marks, _ = h.Store.BoxSeen(ctx, inst)
		}
	}
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	if len(recs) == 0 {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such title")
		return
	}
	rec := pickRec(recs, marks)
	if recPath != "" {
		found := false
		for _, x := range recs {
			if x.Path == recPath {
				rec, found = x, true
				break
			}
		}
		if !found {
			httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such recording")
			return
		}
	}
	var startMs int64
	if start != nil {
		startMs = max(0, *start)
	} else if _, started := boxState(rec, marks); started > 0 {
		startMs = started * 1000
	}
	length := max(rec.Length, rec.Duration) * 1000
	if length > 0 {
		startMs = min(startMs, max(0, length-libResumeMargin))
	}
	title := strings.TrimSpace(rec.Title)
	if title == "" {
		title = strings.TrimSuffix(path.Base(rec.Path), ".ts")
	}
	sref := "1:0:0:0:0:0:0:0:0:0:" + rec.Path
	if recfs.VideoKind(path.Base(rec.Path)) == "video" {
		sref = "4097:0:0:0:0:0:0:0:0:0:" + rec.Path // a plain MP4 / MKV: the file player, not the recording player
	}
	err = h.WC.PlayMovie(ctx, sref, title, startMs)
	if errors.Is(err, webcontrol.ErrNotFound) {
		err = h.WC.Zap(ctx, sref)
	}
	if err != nil {
		writeControlError(w, r, "play", err)
		return
	}
	id := h.newTicket(libTicket{instance: inst, boxPath: rec.Path, boxEntry: entry, expires: h.now().Add(libTicketLife), duration: length})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tvVersion, "t": id, "name": title, "duration": length, "start": startMs})
}

// tvBoxProgress handles the observer's report of a box recording: the box's
// player keeps the position, so only the end counts: the recording is marked
// as seen and the next one of the entry (by season and episode) is offered.
func (h *LibraryHub) tvBoxProgress(w http.ResponseWriter, r *http.Request, t libTicket, state string) {
	out := map[string]any{"v": tvVersion, "ok": true}
	if state != "end" {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	ctx := r.Context()
	if h.Store != nil {
		_ = h.Store.SetBoxSeen(ctx, t.instance, t.boxPath, true, h.now().Unix())
	}
	on, wait := true, int64(10)
	if h.Settings != nil {
		if v, err := h.Settings.Values(ctx, h.SettingsUser); err == nil {
			on, wait = v.Bool(tv.KeyNextEpisode), v.Int(tv.KeyNextEpisodeWait)
		}
	}
	if on {
		if n := h.tvBoxNext(ctx, t); n != nil {
			out["next"], out["wait"] = n, wait
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// tvBoxNext is the recording after the one that ended: the next episode of the
// entry (same season, else the next season's first). nil for a film, a loose
// recording and the last episode.
func (h *LibraryHub) tvBoxNext(ctx context.Context, t libTicket) *tvNextEp {
	recs, _, err := h.tvBoxRecs(ctx, t.instance, t.boxEntry)
	if err != nil {
		return nil
	}
	var cur *index.BoxRec
	for i := range recs {
		if recs[i].Path == t.boxPath {
			cur = &recs[i]
		}
	}
	if cur == nil || cur.Season == 0 || cur.Episode == 0 {
		return nil
	}
	var best *index.BoxRec
	for i := range recs {
		x := &recs[i]
		if x.Season == 0 || x.Episode == 0 || x.Path == cur.Path {
			continue
		}
		if x.Season < cur.Season || (x.Season == cur.Season && x.Episode <= cur.Episode) {
			continue
		}
		if best == nil || x.Season < best.Season || (x.Season == best.Season && x.Episode < best.Episode) {
			best = x
		}
	}
	if best == nil {
		return nil
	}
	return &tvNextEp{K: tvBoxKey(t.instance, t.boxEntry, best.Path), N: tvBoxEpisodeLabel(*best), T: best.Title}
}
