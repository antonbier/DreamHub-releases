package hubs

import (
	"net/http"
	"sort"
	"strconv"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
)

// The tab "Satellites" (docs/PLAN_CHANNEL_LIST.md, B11): the box's
// satellites.xml read only, the satellites the box's services sit on first, the
// transponders of each on request, and the count of services that links to the
// channel finder. Nothing here writes; transponders are not edited (decided
// 2026-11-29). B12 fetches a newer file.

// SatelliteRow is one satellite of the list.
type SatelliteRow struct {
	Key  string `json:"key"`
	Name string `json:"name,omitempty"` // "" for a position the file does not know
	// Transponders is how many the file lists for it.
	Transponders int `json:"transponders"`
	// Services is how many services of the box sit on it (the namespace of their
	// reference); InUse is Services > 0.
	Services int  `json:"services"`
	InUse    bool `json:"inUse"`
}

func satelliteRank(key string) int {
	n, _ := strconv.Atoi(key)
	return n
}

// satelliteRows: GET → the file's satellites with the services of the box on
// them, in use first, then by position from west to east. A position with
// services that the file does not list is there too, without a name.
func (h *Channels) satelliteRows(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := h.refreshIfStale(ctx, false); err != nil {
		httpx.WriteError(w, r, http.StatusBadGateway, "webcontrol_unavailable", "could not read the box's channel list")
		return
	}
	snapshot, latest, err := h.Store.SeenChannels(ctx)
	if err != nil {
		httpx.WriteError(w, r, http.StatusInternalServerError, "internal", "could not read the channel snapshot")
		return
	}
	count := map[string]int{}
	for _, c := range snapshot {
		if k := satelliteKey(c.ServiceRef); k != "" && k != keyTerrestrial && k != keyCable && c.LastLook >= latest {
			count[k]++
		}
	}
	file := h.satelliteFile(ctx)
	rows := make([]SatelliteRow, 0, len(file.list)+len(count))
	seen := map[string]bool{}
	for _, s := range file.list {
		rows = append(rows, SatelliteRow{Key: s.Key, Name: s.Name, Transponders: len(s.Transponders), Services: count[s.Key], InUse: count[s.Key] > 0})
		seen[s.Key] = true
	}
	for k, n := range count {
		if !seen[k] {
			rows = append(rows, SatelliteRow{Key: k, Services: n, InUse: true})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].InUse != rows[j].InUse {
			return rows[i].InUse
		}
		return satelliteRank(rows[i].Key) < satelliteRank(rows[j].Key)
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"satellites": rows, "source": file.path, "found": file.path != ""})
}

// satelliteTransponders: GET /satellites/{key}/transponders → the file's list
// for one satellite.
func (h *Channels) satelliteTransponders(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	for _, s := range h.satelliteFile(r.Context()).list {
		if s.Key == key {
			list := s.Transponders
			if list == nil {
				list = []Transponder{}
			}
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"key": s.Key, "name": s.Name, "transponders": list})
			return
		}
	}
	httpx.WriteError(w, r, http.StatusNotFound, "not_found", "no such satellite in the box's satellites.xml")
}
