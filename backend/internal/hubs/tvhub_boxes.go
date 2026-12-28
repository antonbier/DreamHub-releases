package hubs

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/boxes"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
	"github.com/antonbier/DreamHub/backend/internal/tv"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// *Andere Boxen* (N9, docs/PLAN_TV.md stage 5): the other boxes of the
// household as seen from the TV: which are on, what their tuners do (the
// tuner hint), their live channels and their recordings. Facts and codes
// only; the plugin writes the words and plays the URLs in the normal player.
// Read-only: nothing is zapped, planned or deleted here. "Other" means every
// registered box except the one DreamHub itself runs on (the TV's own).

const (
	tvBoxesMax    = 8  // boxes on the page
	tvBoxesPage   = 20 // live channels or recordings a page
	tvBoxesTimout = 4 * time.Second
	// CodeTVBoxUnknown: no registered box has this id (or it is the TV's own).
	CodeTVBoxUnknown = "tv_box_unknown"
	tvStreamPort     = webcontrol.StreamPort
)

// The tuner hint says what a zap on that box would do. `free`: a tuner is
// idle, a channel starts without disturbing anyone. `watching`: every tuner
// is busy, none records, so a zap takes the picture from whoever watches.
// `recording`: every tuner is busy and one records; a channel on another
// transponder than the recording may not start. `unknown`: the box did not
// say (a Dreambox's about page has no tuner list, an old box, an error).
const (
	TVHintFree      = "free"
	TVHintWatching  = "watching"
	TVHintRecording = "recording"
	TVHintUnknown   = "unknown"
)

// tvTunerHint reduces the tuner states of one box to the hint code and the
// facts the plugin shows: how many tuners, how many busy, what records.
func tvTunerHint(states []webcontrol.TunerState) (hint string, tuners, busy int, rec []string) {
	rec = []string{}
	if len(states) == 0 {
		return TVHintUnknown, 0, 0, rec
	}
	for _, s := range states {
		tuners++
		if s.Busy() {
			busy++
		}
		if s.Rec != "" {
			rec = append(rec, s.Rec)
		}
	}
	switch {
	case busy < tuners:
		return TVHintFree, tuners, busy, rec
	case len(rec) > 0:
		return TVHintRecording, tuners, busy, rec
	}
	return TVHintWatching, tuners, busy, rec
}

// tvTunerOn says what a tuner does with a channel: "live" when a tuner shows
// it, "rec" when one records it, else "". The box names it "19.2° O / ZDF HD",
// so the part after the last " / " is the channel's name.
func tvTunerOn(states []webcontrol.TunerState, name string) string {
	if name == "" {
		return ""
	}
	is := func(s string) bool {
		if i := strings.LastIndex(s, " / "); i >= 0 {
			s = s[i+3:]
		}
		return s != "" && s == name
	}
	on := ""
	for _, s := range states {
		if is(s.Rec) {
			return "rec"
		}
		if is(s.Live) {
			on = "live"
		}
	}
	return on
}

// otherBoxes are the registered boxes except the TV's own, in box order.
func (h *TVHub) otherBoxes() []boxes.Entry {
	if h.Boxes == nil {
		return nil
	}
	var out []boxes.Entry
	for _, e := range h.Boxes.List() {
		if !e.Local {
			out = append(out, e)
		}
	}
	return out
}

func (h *TVHub) otherBox(id string) (boxes.Entry, bool) {
	for _, e := range h.otherBoxes() {
		if e.ID == id {
			return e, true
		}
	}
	return boxes.Entry{}, false
}

// tvBoxHost is where the other box answers: its address without the login.
func tvBoxHost(e boxes.Entry) (scheme, host string, ok bool) {
	u, err := url.Parse(e.URL)
	if err != nil || u.Hostname() == "" {
		return "", "", false
	}
	s := u.Scheme
	if s != "http" && s != "https" {
		s = "http"
	}
	return s, u.Host, true
}

// tvStreamURL is the URL the plugin plays for a live channel of that box:
// enigma2's stream proxy, no login in it.
func tvStreamURL(e boxes.Entry, ref string) string {
	_, host, ok := tvBoxHost(e)
	if !ok || ref == "" {
		return ""
	}
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host
	}
	return "http://" + net.JoinHostPort(strings.Trim(h, "[]"), tvStreamPort) + "/" + ref
}

// tvFileURL is the URL of a recording on that box (its web interface's file
// route, no login in it).
func tvFileURL(e boxes.Entry, path string) string {
	scheme, host, ok := tvBoxHost(e)
	if !ok || path == "" {
		return ""
	}
	return scheme + "://" + host + "/file?" + url.Values{"file": {path}}.Encode()
}

type tvBoxOut struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Online bool     `json:"online"`
	Hint   string   `json:"hint"`
	Tuners int      `json:"tuners"`
	Busy   int      `json:"busy"`
	Rec    []string `json:"rec"`
	// Wake: the box does not answer and DreamHub holds a Wake-on-LAN address for it, so the TV may offer to switch it on.
	Wake bool `json:"wake,omitempty"`
}

// CodeTVBoxNoWake: the box has no Wake-on-LAN address (nothing is invented).
const CodeTVBoxNoWake = "tv_box_no_wake"

// canWake: a box DreamHub can switch on by itself, a Wake-on-LAN packet to the address it holds.
// A box set up with an extension is not here: that one is switched on through the plan the web shows.
func canWake(e boxes.Entry) bool {
	return e.WakeMethod == boxes.WakeWOL && e.WakeMAC != ""
}

// tvBoxWake sends the Wake-on-LAN packet of a box that is off. The TV asks the person first.
func (h *TVHub) tvBoxWake(w http.ResponseWriter, r *http.Request) {
	e, ok := h.boxOr404(w, r)
	if !ok {
		return
	}
	if !canWake(e) || h.Wake == nil {
		httpx.WriteError(w, r, http.StatusConflict, CodeTVBoxNoWake, "this box has no address to switch it on with")
		return
	}
	if err := h.Wake(r.Context(), e.ID); err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, CodeTVBoxNoWake, "the wake-up packet could not be sent")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "sent": true})
}

// readTuners asks one box for its tuners; (nil, false) when it says nothing.
func readTuners(ctx context.Context, e boxes.Entry) ([]webcontrol.TunerState, bool) {
	if e.WC == nil {
		return nil, false
	}
	cctx, cancel := context.WithTimeout(ctx, tvBoxesTimout)
	defer cancel()
	st, err := e.WC.TunerStates(cctx)
	if err != nil {
		return nil, false
	}
	return st, true
}

// tvBoxes answers the page: `{v, items[{id, name, online, hint, tuners, busy,
// rec[]}]}`. A box that does not answer is listed with `online: false` and the
// hint `unknown`; the boxes are asked at the same time.
func (h *TVHub) tvBoxes(w http.ResponseWriter, r *http.Request) {
	list := h.otherBoxes()
	if len(list) > tvBoxesMax {
		list = list[:tvBoxesMax]
	}
	items := make([]tvBoxOut, len(list))
	var wg sync.WaitGroup
	for i, e := range list {
		wg.Add(1)
		go func(i int, e boxes.Entry) {
			defer wg.Done()
			it := tvBoxOut{ID: e.ID, Name: e.Name, Hint: TVHintUnknown, Rec: []string{}}
			it.Wake = canWake(e) && h.Wake != nil && !h.Boxes.Online(e.ID)
			if h.Boxes.Online(e.ID) {
				if st, ok := readTuners(r.Context(), e); ok {
					it.Online = true
					it.Hint, it.Tuners, it.Busy, it.Rec = tvTunerHint(st)
				}
			}
			items[i] = it
		}(i, e)
	}
	wg.Wait()
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"v": tv.Version, "items": items})
}

// pageAfter reads the cursor (an offset) of a boxes list.
func pageAfter(r *http.Request) int {
	n, err := strconv.Atoi(r.URL.Query().Get("after"))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func (h *TVHub) boxOr404(w http.ResponseWriter, r *http.Request) (boxes.Entry, bool) {
	e, ok := h.otherBox(r.PathValue("id"))
	if !ok {
		httpx.WriteError(w, r, http.StatusNotFound, CodeTVBoxUnknown, "no other box with this id")
	}
	return e, ok
}

type tvLiveItem struct {
	Ref  string `json:"ref"`
	Name string `json:"name"`
	URL  string `json:"url"`
	// On: "live" a tuner of that box shows it, "rec" one records it, "" free.
	On string `json:"on"`
	// Now is what the box's guide shows on the channel now (and what follows); absent when the guide has nothing.
	Now *tvNowItem `json:"now,omitempty"`
}

// tvNowItem: the programme on now (title, start, end) and the title of the next one.
type tvNowItem struct {
	Title string `json:"t"`
	Start int64  `json:"s"`
	End   int64  `json:"e"`
	Desc  string `json:"d,omitempty"`
	Next  string `json:"n,omitempty"`
}

// playable: a service entry the player can start (not a marker or a folder).
func tvPlayable(ref string) bool {
	return ref != "" && !strings.HasPrefix(ref, "1:64:") && !strings.HasPrefix(ref, "1:7:") && !strings.HasPrefix(ref, "1:320:")
}

// tvBoxLive answers `GET /tv/boxes/{id}/live?after=`: `{v, box, hint, tuners,
// busy, rec[], items[{ref, name, url, on}], next}` — the channels of the box's
// first bouquet, 20 a page, with the tuner hint of that box. `box` false: the
// box did not answer (no items, the hint is `unknown`).
func (h *TVHub) tvBoxLive(w http.ResponseWriter, r *http.Request) {
	e, ok := h.boxOr404(w, r)
	if !ok {
		return
	}
	out := map[string]any{"v": tv.Version, "box": false, "hint": TVHintUnknown, "tuners": 0, "busy": 0, "rec": []string{}, "items": []tvLiveItem{}}
	if e.WC == nil || !h.Boxes.Online(e.ID) {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	cctx, cancel := context.WithTimeout(r.Context(), 2*tvBoxesTimout)
	defer cancel()
	bqs, err := e.WC.Bouquets(cctx)
	if err != nil || len(bqs) == 0 {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	bqRef := tvPickBouquet(bqs, r.URL.Query().Get("bouquet"))
	svcs, err := e.WC.Services(cctx, bqRef)
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	var nowNext map[string]webcontrol.NowNext
	if nn, err := e.WC.EPGNowNext(cctx, bqRef); err == nil { // best effort: a box without a guide still lists its channels
		nowNext = make(map[string]webcontrol.NowNext, len(nn))
		for _, x := range nn {
			nowNext[x.ServiceReference] = x
		}
	}
	states, _ := readTuners(cctx, e)
	hint, tuners, busy, rec := tvTunerHint(states)
	var play []webcontrol.Service
	for _, s := range svcs {
		if tvPlayable(s.ServiceReference) {
			play = append(play, s)
		}
	}
	from := min(pageAfter(r), len(play))
	to := min(from+tvBoxesPage, len(play))
	items := make([]tvLiveItem, 0, to-from)
	for _, s := range play[from:to] {
		it := tvLiveItem{Ref: s.ServiceReference, Name: s.ServiceName,
			URL: tvStreamURL(e, s.ServiceReference), On: tvTunerOn(states, s.ServiceName)}
		if x, ok := nowNext[s.ServiceReference]; ok && x.Now != nil && x.Now.Title != "" {
			it.Now = &tvNowItem{Title: x.Now.Title, Start: x.Now.Start, End: x.Now.Start + x.Now.Duration, Desc: x.Now.Description}
			if x.Next != nil {
				it.Now.Next = x.Next.Title
			}
		}
		items = append(items, it)
	}
	out["box"], out["hint"], out["tuners"], out["busy"], out["rec"], out["items"] = true, hint, tuners, busy, rec, items
	if to < len(play) {
		out["next"] = strconv.Itoa(to)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

type tvBoxRecording struct {
	Ref     string `json:"ref"`
	Title   string `json:"title"`
	Service string `json:"service"`
	Start   int64  `json:"start"`
	Length  int64  `json:"length"` // seconds, 0 when the box gave none
	Size    int64  `json:"size"`
	URL     string `json:"url"`
	// P is a TMDB poster path when one was found (`/library/image?instance=tmdb&kind=poster&ref=<P>`).
	P string `json:"p,omitempty"`
}

// parseLength reads the box's "43:20" or "1:02:03" (minutes:seconds or
// hours:minutes:seconds) as seconds; 0 for anything else.
func parseLength(s string) int64 {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0
	}
	var total int64
	for _, p := range parts {
		n, err := strconv.ParseInt(p, 10, 64)
		if err != nil || n < 0 {
			return 0
		}
		total = total*60 + n
	}
	return total
}

// tvBoxRecordings answers `GET /tv/boxes/{id}/recordings?after=`: `{v, box,
// items[{ref, title, service, start, length, size, url}], next}`, newest
// first, 20 a page. `box` false: the box did not answer.
func (h *TVHub) tvBoxRecordings(w http.ResponseWriter, r *http.Request) {
	e, ok := h.boxOr404(w, r)
	if !ok {
		return
	}
	out := map[string]any{"v": tv.Version, "box": false, "items": []tvBoxRecording{}}
	if e.WC == nil || !h.Boxes.Online(e.ID) {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	cctx, cancel := context.WithTimeout(r.Context(), 2*tvBoxesTimout)
	defer cancel()
	movies, err := e.WC.MovieList(cctx)
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	sort.SliceStable(movies, func(i, j int) bool { return movies[i].Time > movies[j].Time })
	from := min(pageAfter(r), len(movies))
	to := min(from+tvBoxesPage, len(movies))
	items := make([]tvBoxRecording, 0, to-from)
	for _, m := range movies[from:to] {
		items = append(items, tvBoxRecording{Ref: m.ServiceReference, Title: m.Title, Service: m.ServiceName,
			Start: int64(m.Time), Length: parseLength(m.Length), Size: int64(m.FileSize), URL: tvFileURL(e, m.Filename)})
	}
	h.tvRecordingPosters(cctx, items)
	out["box"], out["items"] = true, items
	if to < len(movies) {
		out["next"] = strconv.Itoa(to)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// tvRecordingPosters gives a recording a poster from TMDB (the same lookup the library uses for this box's
// recordings), all of a page at once, and only what answers in time: a recording without one stays a text row.
func (h *TVHub) tvRecordingPosters(ctx context.Context, items []tvBoxRecording) {
	if h.Library == nil || h.Library.BoxLookup == nil {
		return
	}
	pl, ok := h.Library.BoxLookup.(boxmatch.PosterLookup)
	if !ok {
		return
	}
	pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := range items {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			items[i].P = pl.Poster(pctx, "film", items[i].Title, 0)
		}(i)
	}
	wg.Wait()
}

// tvPickBouquet is the reference of the bouquet asked for (by its reference), else the first.
func tvPickBouquet(bqs []webcontrol.Service, want string) string {
	for _, b := range bqs {
		if want != "" && b.ServiceReference == want {
			return b.ServiceReference
		}
	}
	return bqs[0].ServiceReference
}

type tvBouquet struct {
	Ref  string `json:"ref"`
	Name string `json:"name"`
}

// tvBoxBouquets answers `GET /tv/boxes/{id}/bouquets`: `{v, box, items[{ref, name}]}`, the box's own bouquets.
func (h *TVHub) tvBoxBouquets(w http.ResponseWriter, r *http.Request) {
	e, ok := h.boxOr404(w, r)
	if !ok {
		return
	}
	out := map[string]any{"v": tv.Version, "box": false, "items": []tvBouquet{}}
	if e.WC == nil || !h.Boxes.Online(e.ID) {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	cctx, cancel := context.WithTimeout(r.Context(), 2*tvBoxesTimout)
	defer cancel()
	bqs, err := e.WC.Bouquets(cctx)
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	items := make([]tvBouquet, 0, len(bqs))
	for _, b := range bqs {
		items = append(items, tvBouquet{Ref: b.ServiceReference, Name: b.ServiceName})
	}
	out["box"], out["items"] = true, items
	httpx.WriteJSON(w, http.StatusOK, out)
}

type tvEPGItem struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Start int64  `json:"start"`
	End   int64  `json:"end"`
	Desc  string `json:"desc,omitempty"`
}

// tvBoxEPG answers `GET /tv/boxes/{id}/epg?bouquet=&sref=&day=`: the programme of one channel of that box
// for one day (0 today ... 6), `{v, box, items[{id, title, start, end, desc}]}` in time order. The box's own
// guide is read for the bouquet of the day and cut down to the channel: another box on another dish has
// other channels and other programmes.
func (h *TVHub) tvBoxEPG(w http.ResponseWriter, r *http.Request) {
	e, ok := h.boxOr404(w, r)
	if !ok {
		return
	}
	out := map[string]any{"v": tv.Version, "box": false, "items": []tvEPGItem{}}
	sref := r.URL.Query().Get("sref")
	day, _ := strconv.Atoi(r.URL.Query().Get("day"))
	if sref == "" || day < 0 || day > 6 {
		httpx.WriteError(w, r, http.StatusBadRequest, "invalid_query", "sref and day (0 to 6) are needed")
		return
	}
	if e.WC == nil || !h.Boxes.Online(e.ID) {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	cctx, cancel := context.WithTimeout(r.Context(), 3*tvBoxesTimout)
	defer cancel()
	bqs, err := e.WC.Bouquets(cctx)
	if err != nil || len(bqs) == 0 {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	loc := h.zone(r.Context())
	now := time.Now().In(loc)
	from := time.Date(now.Year(), now.Month(), now.Day()+day, 0, 0, 0, 0, loc)
	events, err := e.WC.EPGMulti(cctx, tvPickBouquet(bqs, r.URL.Query().Get("bouquet")), from.Unix(), from.AddDate(0, 0, 1).Unix())
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	items := []tvEPGItem{}
	for _, ev := range events {
		if ev.ServiceReference != sref {
			continue
		}
		items = append(items, tvEPGItem{ID: ev.ID, Title: ev.Title, Start: ev.Start, End: ev.Start + ev.Duration, Desc: ev.Description})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Start < items[j].Start })
	out["box"], out["items"] = true, items
	httpx.WriteJSON(w, http.StatusOK, out)
}

type tvTimerItem struct {
	Title    string `json:"title"`
	Service  string `json:"service"`
	Start    int64  `json:"start"`
	End      int64  `json:"end"`
	Disabled bool   `json:"off,omitempty"`
	Repeated bool   `json:"rep,omitempty"`
	Desc     string `json:"desc,omitempty"`
}

// tvBoxTimers answers `GET /tv/boxes/{id}/timers`: `{v, box, items[...]}` read only, in time order. The TV changes
// no timer of another box (preview and confirm stays in the web).
func (h *TVHub) tvBoxTimers(w http.ResponseWriter, r *http.Request) {
	e, ok := h.boxOr404(w, r)
	if !ok {
		return
	}
	out := map[string]any{"v": tv.Version, "box": false, "items": []tvTimerItem{}}
	if e.WC == nil || !h.Boxes.Online(e.ID) {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	cctx, cancel := context.WithTimeout(r.Context(), 2*tvBoxesTimout)
	defer cancel()
	timers, err := e.WC.TimerList(cctx)
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, out)
		return
	}
	items := make([]tvTimerItem, 0, len(timers))
	for _, t := range timers {
		if t.JustPlay {
			continue
		}
		items = append(items, tvTimerItem{Title: t.Name, Service: t.ServiceName, Start: t.Begin, End: t.End, Disabled: t.Disabled, Repeated: t.Repeated != 0, Desc: t.Description})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Start < items[j].Start })
	out["box"], out["items"] = true, items
	httpx.WriteJSON(w, http.StatusOK, out)
}
