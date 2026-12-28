package hubs

import (
	"context"
	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/tmdb"
	"net/http"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
	"github.com/antonbier/DreamHub/backend/internal/library/index"
)

// Box recordings in the library (L3e; docs/LIBRARY_MODEL.md, "Where data
// lives with several boxes"): the box a request is addressed to gives its
// recognised recordings to the list, the search and the *Box* chip. They are
// per box: another box's recordings never show. What a recording was
// recognised as is at best probable (internal/library/boxmatch), so it is its
// own entry until the person says it is the same title as one on a server.

// BoxRecordings reads the recordings of the box a context is addressed to.
// ok is false when they cannot be read (off the box and no list to fall back
// to).
type BoxRecordings interface {
	LibraryRecordings(ctx context.Context) (recs []boxmatch.Recording, ok bool)
}

// boxRefresh is how old a box's entries may get before a request starts a
// new read in the background.
const boxRefresh = 5 * time.Minute

type boxSync struct {
	mu      sync.Mutex
	running map[string]bool
	// read lets one box be read at a time (several boxes, small hardware).
	read sync.Mutex
}

// boxScope is the instance id of the box the request is addressed to ("" when
// recordings cannot be read at all).
func (h *LibraryHub) boxScope(ctx context.Context) string {
	if h.Recordings == nil {
		return ""
	}
	return index.BoxInstance(box.Key(ctx))
}

// refreshBox brings the box's entries up to date: the first time before the
// answer (reading the folders is fast; the person asked for the list), later
// in the background once they are older than boxRefresh.
func (h *LibraryHub) refreshBox(ctx context.Context) {
	if h.Recordings == nil {
		return
	}
	id := box.Key(ctx)
	st, _ := h.Index.BoxState(ctx, id)
	if st.SyncedAt != 0 && h.now().Sub(time.Unix(st.SyncedAt, 0)) < boxRefresh {
		return
	}
	if st.SyncedAt == 0 {
		// The first read runs before the answer, but only for the caller that is admitted: another caller meanwhile
		// answers from the snapshot there is (none yet) instead of starting a second read of the locations.
		if h.admitRefresh(id) {
			defer h.releaseRefresh(id)
			h.syncBox(ctx, id)
		}
		return
	}
	h.refreshInBackground(ctx, id)
}

// admitRefresh lets one read of a box's locations run at a time, for every caller (the library routes and the folder
// view alike). False: one is running already.
func (h *LibraryHub) admitRefresh(id string) bool {
	h.boxes.mu.Lock()
	defer h.boxes.mu.Unlock()
	if h.boxes.running == nil {
		h.boxes.running = map[string]bool{}
	}
	if h.boxes.running[id] {
		return false
	}
	h.boxes.running[id] = true
	return true
}

func (h *LibraryHub) releaseRefresh(id string) {
	h.boxes.mu.Lock()
	delete(h.boxes.running, id)
	h.boxes.mu.Unlock()
}

// refreshInBackground starts the read of the box when none runs, and returns at once.
func (h *LibraryHub) refreshInBackground(ctx context.Context, id string) {
	if !h.admitRefresh(id) {
		return
	}
	bg := box.With(context.WithoutCancel(ctx), id)
	go func() {
		defer h.releaseRefresh(id)
		h.syncBox(bg, id)
	}()
}

func (h *LibraryHub) syncBox(ctx context.Context, id string) {
	recs, ok := h.Recordings.LibraryRecordings(ctx)
	if !ok {
		return // unreadable: what was recognised before stays
	}
	var markers []string
	if h.Markers != nil {
		markers = h.Markers(ctx)
	}
	res := boxmatch.Build(ctx, recs, boxmatch.Options{Year: h.now().UTC().Year(), Markers: markers, Lookup: h.BoxLookup})
	if err := h.Index.SyncBox(ctx, id, res); err != nil && h.Logger != nil {
		h.Logger.Warn("library: reading the recordings of a box", "box", id, "err", err)
	}
}

// boxView is what the *Box* chip and its hint need.
type boxView struct {
	Instance   string `json:"instance"`
	Available  bool   `json:"available"`
	Entries    int    `json:"entries"`
	Recordings int    `json:"recordings"`
	Unmatched  int    `json:"unmatched"`
	// UnmatchedBy splits Unmatched by why: unknown (no sign of a film or a
	// series: news, shows, sport), film_open (a film the lookup could not
	// settle), stub, no_title.
	UnmatchedBy map[string]int `json:"unmatchedBy,omitempty"`
	SyncedAt    int64          `json:"syncedAt,omitempty"`
	// Plugin is the state of the data of other plugins on the receiver (counts only, never titles).
	Plugin *pluginView `json:"plugin,omitempty"`
	// Outside counts the calls that went out to TMDB since DreamHub started (no titles): what was asked of the
	// service, not what DreamHub's own caches answered.
	Outside *tmdb.Counts `json:"outside,omitempty"`
}

// pluginView is what the status shows about the plugin source, apart from the library's own numbers.
type pluginView struct {
	Enabled     bool   `json:"enabled"`
	State       string `json:"state"` // ok, absent, unsupported, busy
	Reason      string `json:"reason,omitempty"`
	Checked     int64  `json:"checked"`   // titles asked for
	Found       int64  `json:"found"`     // one clear answer
	Ambiguous   int64  `json:"ambiguous"` // more than one, so no answer
	Asked       int64  `json:"asked"`     // rows that asked this source
	Denied      int64  `json:"denied"`    // rows turned away: the switch is off or the box is not the receiver DreamHub runs on
	LastError   string `json:"lastError,omitempty"`
	LastSuccess int64  `json:"lastSuccess,omitempty"`
	// FileModified: when EventDataManager's file was last written (the file's age, not the age of a title's data).
	FileModified int64 `json:"fileModified,omitempty"`
	// DreamMediaInfo is the second source, apart from EventDataManager: its text and rating on a title's page.
	DreamMediaInfo *dmiView `json:"dreamMediaInfo,omitempty"`
}

type dmiView struct {
	Available    bool  `json:"available"`
	FileModified int64 `json:"fileModified,omitempty"`
}

func (h *LibraryHub) pluginView(ctx context.Context) *pluginView {
	if h.Plugin == nil || h.Plugin.Source == nil {
		return nil
	}
	v := &pluginView{Enabled: true}
	if h.Settings != nil {
		if vals, err := h.Settings.Values(ctx, h.SettingsUser); err == nil {
			v.Enabled = connector.PluginDataOn(vals)
		}
	}
	if !v.Enabled {
		v.State = "off"
		h.Plugin.Forget()
		return v
	}
	if t, ok := h.Plugin.Titles.(interface{ FileModified() time.Time }); ok {
		m := t.FileModified()
		v.DreamMediaInfo = &dmiView{Available: !m.IsZero()}
		if !m.IsZero() {
			v.DreamMediaInfo.FileModified = m.Unix()
		}
	}
	v.Asked, v.Denied = h.Plugin.Asked.Load(), h.Plugin.Denied.Load()
	st := h.Plugin.Source.Status()
	v.LastError = st.LastError
	if !st.FileModified.IsZero() {
		v.FileModified = st.FileModified.Unix()
	}
	v.State, v.Reason, v.Checked, v.Found, v.Ambiguous = string(st.State), st.Reason, st.Checked, st.Found, st.Ambiguous
	if !st.LastSuccess.IsZero() {
		v.LastSuccess = st.LastSuccess.Unix()
	}
	return v
}

// boxInfo answers for the box of the request: how many recordings are in the
// library and how many stay under Recordings only.
func (h *LibraryHub) boxInfo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if h.Recordings == nil {
		httpx.WriteJSON(w, http.StatusOK, boxView{})
		return
	}
	h.refreshBox(ctx)
	st, err := h.Index.BoxState(ctx, box.Key(ctx))
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the index")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, boxView{Instance: st.Instance, Available: st.SyncedAt != 0, Entries: st.Entries,
		Recordings: st.Recordings, Unmatched: st.Unmatched, UnmatchedBy: st.Reasons, SyncedAt: st.SyncedAt, Plugin: h.pluginView(ctx), Outside: h.outside()})
}

// boxParam turns the chip's name into the box's instance id.
func (h *LibraryHub) boxParam(ctx context.Context, instance string) string {
	if instance == "box" {
		return h.boxScope(ctx)
	}
	return instance
}

func (h *LibraryHub) outside() *tmdb.Counts {
	if h.Outside == nil {
		return nil
	}
	c := h.Outside()
	return &c
}
