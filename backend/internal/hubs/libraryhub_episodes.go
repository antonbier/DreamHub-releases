package hubs

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/library/instances"
	"github.com/antonbier/DreamHub/backend/internal/naming"
)

// Which servers have each episode of a series (docs/PLAN_LIBRARY.md, the
// series page: "per episode three boxes"). Episodes of the servers that hold
// the merged series are matched by season and episode number — never by
// title — and read live; a server that cannot be asked is listed with its
// reason, not left out. The box's recordings carry no episode number in the
// index, so the box is answered for the series as a whole.

type episodeServer struct {
	Instance string `json:"instance"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Status   string `json:"status"` // ok | offline | no_right | error
}

type episodeCopy struct {
	Instance   string `json:"instance"`
	Ref        string `json:"ref"`
	Watched    bool   `json:"watched,omitempty"`
	Size       int64  `json:"size,omitempty"`
	Resolution string `json:"resolution,omitempty"`
	// Time (a recording's broadcast, UTC seconds) and Duration (seconds) of a box copy.
	Time     int64 `json:"time,omitempty"`
	Duration int64 `json:"duration,omitempty"`
	// ViewOffset (ms) is where it was left when it was neither seen nor untouched.
	ViewOffset int64 `json:"viewOffset,omitempty"`
}

type episodeRow struct {
	Season int           `json:"season"`
	Index  int           `json:"index"`
	Title  string        `json:"title,omitempty"`
	On     []episodeCopy `json:"on"`
	// From the guide (a metadata source): the first broadcast, and whether
	// the episode is aired but on no server that could be asked.
	AirDate string `json:"airDate,omitempty"`
	Missing bool   `json:"missing,omitempty"`
	// The guide's description and picture of the episode (a TMDB image path).
	Overview string `json:"overview,omitempty"`
	Still    string `json:"still,omitempty"`
	// The server's own summary and length (minutes) of the episode.
	Summary string `json:"summary,omitempty"`
	Minutes int    `json:"minutes,omitempty"`
}

// chainStep is one source of the episode list's fallback chain and how it
// went (docs/PLAN_LIBRARY.md, decision 15): serienrecorder → tmdb → tvmaze →
// omdb → servers.
type chainStep struct {
	Name   string `json:"name"`
	Status string `json:"status"` // used | not_connected | not_found | skipped | no_list | unavailable
}

// Statuses only the library adds to the guide's own.
const (
	// chainNoList: the source is connected but has no episode list to give —
	// SerienRecorder's web API names markers and upcoming broadcasts only,
	// and DreamHub reads OMDb for ratings.
	chainNoList      = "no_list"
	chainUnavailable = "unavailable"
)

// newEpisodeDays is how long an aired episode that is on no server is "new"
// rather than "missing".
const newEpisodeDays = 7

// guideGaps counts what a guide lists as aired and no server has: Fresh were
// first broadcast within newEpisodeDays (the UTC calendar day decides, never
// the screen's time zone), Missing earlier. Specials (season 0) and episodes
// without a date are not counted: their absence says nothing.
func guideGaps(guide []naming.EpisodeInfo, have map[[2]int]bool, now time.Time) (missing, fresh int, gap map[[2]int]bool) {
	gap = map[[2]int]bool{}
	today := now.UTC().Truncate(24 * time.Hour)
	for _, e := range guide {
		if e.Season <= 0 || e.Number <= 0 || have[[2]int{e.Season, e.Number}] {
			continue
		}
		d, err := time.Parse("2006-01-02", e.AirDate)
		if err != nil || d.After(today) {
			continue
		}
		gap[[2]int{e.Season, e.Number}] = true
		if today.Sub(d) <= newEpisodeDays*24*time.Hour {
			fresh++
		} else {
			missing++
		}
	}
	return missing, fresh, gap
}

func (h *LibraryHub) episodePresence(w http.ResponseWriter, r *http.Request) {
	i, ok := h.instance(w, r)
	if !ok {
		return
	}
	user, _ := httpx.User(r.Context())
	rows, err := h.Index.Members(r.Context(), i.ID, r.PathValue("ref"), h.boxScopes(r.Context()))
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	if len(rows) == 0 {
		httpx.WriteError(w, r, http.StatusNotFound, CodeLibraryNotFound, "no such item in the library")
		return
	}
	servers := []episodeServer{}
	byKey := map[[2]int]*episodeRow{}
	boxOnly := map[[2]int]bool{} // keys a box copy was seen for
	var order [][2]int
	box := false
	boxInst := ""
	boxLoose := 0 // recordings of the box whose episode the guide text does not name
	title, titleKey := "", ""
	for _, row := range rows {
		if title == "" && !index.IsBox(row.Instance) {
			title, titleKey = row.Title, row.TitleKey
		}
		if index.IsBox(row.Instance) {
			box, boxInst = true, row.Instance
			recs, _ := h.Index.BoxRecs(r.Context(), row.Instance, row.Ref)
			var seen map[string]bool
			if h.Store != nil {
				seen, _ = h.Store.BoxSeen(r.Context(), row.Instance)
			}
			for _, rec := range recs {
				if rec.Season <= 0 || rec.Episode <= 0 {
					boxLoose++
					continue
				}
				k := [2]int{rec.Season, rec.Episode}
				e := byKey[k]
				if e == nil {
					e = &episodeRow{Season: rec.Season, Index: rec.Episode, On: []episodeCopy{}}
					byKey[k] = e
					order = append(order, k)
				}
				if e.Title == "" {
					e.Title = rec.Title
				}
				boxOnly[k] = true
				wasSeen, started := boxState(rec, seen)
				e.On = append(e.On, episodeCopy{Instance: row.Instance, Ref: rec.Path, Size: rec.Size, Watched: wasSeen, ViewOffset: started * 1000, Time: rec.Time, Duration: rec.Duration})
			}
			continue
		}
		if row.Kind != "series" {
			continue
		}
		in, found, _ := h.Instances.ByID(r.Context(), row.Instance)
		if !found {
			continue
		}
		s := episodeServer{Instance: in.ID, Name: in.Name, Kind: in.Kind}
		switch {
		case in.Pending || !h.Instances.WorthTrying(in.Slot):
			s.Status = skipOffline
		case !h.allowed(user, in.Kind):
			s.Status = skipNoRight
		default:
			eps, err := h.episodesOf(r.Context(), in, row.Ref)
			switch {
			case err == nil:
				s.Status = "ok"
				for _, ep := range eps {
					k := [2]int{ep.ParentIndex, ep.Index}
					e := byKey[k]
					if e == nil {
						e = &episodeRow{Season: ep.ParentIndex, Index: ep.Index, On: []episodeCopy{}}
						byKey[k] = e
						order = append(order, k)
					}
					if e.Title == "" {
						e.Title = ep.Title
					}
					if e.Summary == "" {
						e.Summary = ep.Summary
					}
					if e.Minutes == 0 && ep.Duration > 0 {
						e.Minutes = int(ep.Duration / 60000)
					}
					c := episodeCopy{Instance: in.ID, Ref: ep.Ref, Watched: ep.Watched()}
					if !c.Watched {
						c.ViewOffset = ep.ViewOffset
					}
					if len(ep.Versions) > 0 {
						c.Resolution = ep.Versions[0].Resolution
					}
					for _, v := range ep.Versions[:min(1, len(ep.Versions))] {
						for _, p := range v.Parts {
							c.Size += p.Size
						}
					}
					e.On = append(e.On, c)
				}
			case errors.Is(err, library.ErrUnreachable):
				s.Status = skipOffline
			default:
				s.Status = skipError
			}
		}
		servers = append(servers, s)
	}
	answered := false
	for _, s := range servers {
		answered = answered || s.Status == "ok"
	}
	if boxInst != "" {
		// The box is a source too (after `answered`: it says nothing of what a server has).
		servers = append(servers, episodeServer{Instance: boxInst, Name: "", Kind: "box", Status: "ok"})
	}
	have := map[[2]int]bool{}
	for k, e := range byKey {
		if len(e.On) > 0 {
			have[k] = true
		}
	}
	// A daily series has no season arithmetic: no guide is asked for it.
	daily := false
	if h.Store != nil && titleKey != "" {
		if f, found, _ := h.Store.LibraryFollow(r.Context(), titleKey); found {
			daily = f.Daily
		}
	}
	var guide EpisodeGuide
	if h.Guides != nil && !daily && title != "" {
		guide = h.Guides.SeriesGuide(r.Context(), user, title)
	}
	missing, fresh := 0, 0
	if len(guide.Episodes) > 0 {
		var gap map[[2]int]bool
		if answered {
			missing, fresh, gap = guideGaps(guide.Episodes, have, h.now())
		}
		for _, ge := range guide.Episodes {
			if ge.Season < 0 || ge.Number <= 0 {
				continue
			}
			k := [2]int{ge.Season, ge.Number}
			e := byKey[k]
			if e == nil {
				e = &episodeRow{Season: ge.Season, Index: ge.Number, On: []episodeCopy{}}
				byKey[k] = e
				order = append(order, k)
			}
			// A recording's own title is the broadcast's long one: where only
			// the box has the episode, the guide's name is the better title.
			if e.Title == "" || (boxOnly[k] && ge.Name != "" && !hasServerCopy(e.On)) {
				e.Title = ge.Name
			}
			e.AirDate, e.Missing = ge.AirDate, gap[k]
			e.Overview, e.Still = ge.Overview, ge.Still
		}
	}
	sort.Slice(order, func(a, b int) bool {
		if order[a][0] != order[b][0] {
			return order[a][0] < order[b][0]
		}
		return order[a][1] < order[b][1]
	})
	out := make([]*episodeRow, 0, len(order))
	for _, k := range order {
		out = append(out, byKey[k])
	}
	chain := []chainStep{{Name: "serienrecorder", Status: chainNoList}}
	for _, s := range guide.Sources {
		chain = append(chain, chainStep{Name: s.Name, Status: s.Status})
	}
	chain = append(chain, chainStep{Name: "omdb", Status: chainNoList})
	if answered {
		chain = append(chain, chainStep{Name: "servers", Status: GuideUsed})
	} else {
		chain = append(chain, chainStep{Name: "servers", Status: chainUnavailable})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"servers": servers, "box": box, "boxLoose": boxLoose, "episodes": out,
		"chain": chain, "guide": guide.Source, "daily": daily,
		"missing": missing, "fresh": fresh,
	})
}

// episodesOf reads every episode of one series from one server. Specials
// (season 0) are kept; an episode without a number cannot be matched and is
// dropped.
func (h *LibraryHub) episodesOf(ctx context.Context, in instances.Instance, showRef string) ([]library.Item, error) {
	d, c, err := h.conn(ctx, in)
	if err != nil {
		return nil, err
	}
	var leaves []library.Item
	err = h.call(ctx, in, 60*time.Second, func(ctx context.Context) error {
		show, err := d.Item(ctx, c, showRef)
		if err != nil {
			return err
		}
		leaves, err = h.leaves(ctx, d, c, show)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := leaves[:0]
	for _, l := range leaves {
		if l.Type == "episode" && l.Index > 0 {
			out = append(out, l)
		}
	}
	return out, nil
}

// hasServerCopy says whether any copy is on a server (not the box).
func hasServerCopy(on []episodeCopy) bool {
	for _, c := range on {
		if !index.IsBox(c.Instance) {
			return true
		}
	}
	return false
}
