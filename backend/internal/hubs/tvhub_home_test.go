package hubs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"encoding/json"

	"github.com/antonbier/DreamHub/backend/internal/library"
)

// The start page over a real index (Plex, Jellyfin, Emby mocks): the rows are
// the library's own cards in the fixed order, the evening row holds only films
// not seen yet, at most five, and nothing is longer than a row of the TV view.
func TestTVHomeRowsAndEveningCards(t *testing.T) {
	for _, tc := range libCases() {
		t.Run(tc.name, func(t *testing.T) {
			e := newLibEnv(t, []library.Driver{tc.driver}, tc.cfg)
			e.hub.Now = func() time.Time { return time.Now() }
			e.hub.Refresh(context.Background())

			th := &TVHub{Library: e.hub, Now: time.Now}
			w := httptest.NewRecorder()
			th.home(w, httptest.NewRequest("GET", "/api/v1/tv/home", nil))
			if w.Code != http.StatusOK {
				t.Fatalf("%d: %s", w.Code, w.Body)
			}
			var out struct {
				V    int
				Rows []struct {
					ID    string
					Items []tvCard
					Link  string
				}
				Status map[string]any
				Names  map[string]string
				Off    []string
			}
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			ids := ""
			for _, r := range out.Rows {
				ids += r.ID + " "
				if len(r.Items) > tvRowSize {
					t.Errorf("row %s has %d cards", r.ID, len(r.Items))
				}
			}
			if out.V != 1 || ids != "continue tonight new evening " || out.Status["box"] != false {
				t.Fatalf("home: %s", w.Body)
			}
			if len(out.Names) == 0 {
				t.Errorf("home names none of the sources: %s", w.Body)
			}
			for _, r := range out.Rows {
				for _, c := range r.Items {
					for _, l := range c.S {
						if out.Names[string(l)] == "" {
							t.Errorf("card %s has the source %q, home names only %v", c.K, string(l), out.Names)
						}
					}
				}
			}
			if len(out.Rows[0].Items) == 0 && len(out.Rows[2].Items) == 0 {
				t.Errorf("the library has titles, but continue and new are both empty: %s", w.Body)
			}
			if r := out.Rows[1]; r.Link != "tonight" || len(r.Items) != 0 {
				t.Errorf("tonight: %+v", r)
			}
			ev := out.Rows[3].Items
			if len(ev) > tvEveningMax {
				t.Errorf("evening has %d cards", len(ev))
			}
			films := map[string]bool{}
			if cards, _, _, err := e.hub.tvRowCards(context.Background(), "films", "", &tvRowOpts{}); err == nil {
				for _, c := range cards {
					films[c.K] = true
				}
			}
			for _, c := range ev {
				if c.W != 0 || !films[c.K] {
					t.Errorf("evening card %+v: not an unseen film", c)
				}
			}
		})
	}
}
