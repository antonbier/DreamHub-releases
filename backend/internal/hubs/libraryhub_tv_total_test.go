package hubs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
)

// tvFixture builds the recordings of one box: every tenth is unmatched and undated (Time 0), two of ten are unmatched and dated, the
// rest are dated episodes of one series (matched). Times are distinct, so the order of the dated ones is exact. The unmatched are
// below the index's cap on them (boxmatch.MaxLeft), so the total is exactly n.
func tvFixture(n int) (recs []boxmatch.Recording, datedTimes []int64) {
	for i := 0; i < n; i++ {
		at := int64(100000 + i*7)
		var r boxmatch.Recording
		switch i % 10 {
		case 0:
			r = rec(fmt.Sprintf("Undatiert %d", i), "", 0)
		case 1, 2:
			r = rec(fmt.Sprintf("Sendung %d", i), "", at)
		default:
			r = rec("Eine Serie", fmt.Sprintf("Staffel 1, Folge %d: Titel", i), at)
			r.Path = fmt.Sprintf("/media/hdd/movie/serie-%d.ts", i)
		}
		if r.Time != 0 {
			datedTimes = append(datedTimes, r.Time)
		}
		recs = append(recs, r)
	}
	return recs, datedTimes
}

// A5: tv/recordings answers "total", all recordings of this box counted before the cut at 300; the cut keeps the 300 newest,
// undated ones last, and nothing of another box counts.
func TestTVRecordingsTotalCountsBeforeTheCut(t *testing.T) {
	for _, n := range []int{0, 1, 299, 300, 301, 781} {
		n := n
		t.Run(fmt.Sprintf("n=%d", n), func(t *testing.T) {
			recs, dated := tvFixture(n)
			var other []boxmatch.Recording // a second box with newer recordings: none may show or count
			for i := 0; i < 50; i++ {
				other = append(other, rec(fmt.Sprintf("Fremde Sendung %d", i), "", int64(900000+i)))
			}
			fb := &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": recs, "other": other}}
			e := newBoxEnv(t, fb)
			e.hub.Store = e.st
			ask := func(id string) (total *int, items []tvRecording) {
				ctx := box.With(context.Background(), id)
				user, _ := e.st.EnsureDefaultUser(ctx)
				r := httptest.NewRequest("GET", "/x", nil).WithContext(httpx.WithUser(ctx, user))
				w := httptest.NewRecorder()
				http.HandlerFunc(e.hub.tvRecordings).ServeHTTP(w, r)
				var got struct {
					Total *int          `json:"total"`
					Items []tvRecording `json:"items"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
					t.Fatalf("%s: %d %v", id, w.Code, err)
				}
				return got.Total, got.Items
			}
			if ot, oi := ask("other"); ot == nil || *ot != 50 || len(oi) != 50 { // the other box is read first: its rows are in the index
				t.Fatalf("other box: total %v, %d items", ot, len(oi))
			}
			total, items := ask("main")
			if total == nil || *total != n {
				t.Fatalf("total %v, want %d", total, n)
			}
			cut := n
			if cut > 300 {
				cut = 300
			}
			if len(items) != cut {
				t.Fatalf("%d items, want %d", len(items), cut)
			}
			// exact order: the dated ones newest first, then the undated ones; none of the other box
			sort.Slice(dated, func(i, j int) bool { return dated[i] > dated[j] })
			wantDated := len(dated)
			if wantDated > cut {
				wantDated = cut
			}
			// the cut: the rows are unique and the undated places go to undated recordings of this box (the order among them is not
			// promised, so membership is checked, not position)
			eligible := map[string]bool{}
			for _, r := range recs {
				if r.Time == 0 {
					eligible[r.Title] = true
				}
			}
			seen := map[string]bool{}
			undated := 0
			for i, it := range items {
				if seen[it.K] {
					t.Fatalf("item %d: %q (%s) is listed twice", i, it.T, it.K)
				}
				seen[it.K] = true
				if it.Ts == 0 {
					undated++
					if !eligible[it.T] {
						t.Fatalf("item %d: undated %q is not an undated recording of this box", i, it.T)
					}
				}
			}
			if undated != cut-wantDated {
				t.Fatalf("%d undated rows in the cut, want %d (the places after the %d dated ones)", undated, cut-wantDated, wantDated)
			}
			for i, it := range items {
				if len(it.T) >= 6 && it.T[:6] == "Fremde" {
					t.Fatalf("item %d is of the other box: %q", i, it.T)
				}
				if i < wantDated {
					if it.Ts != dated[i] {
						t.Fatalf("item %d: time %d, want %d (the newest first, the cut keeps the newest)", i, it.Ts, dated[i])
					}
				} else if it.Ts != 0 {
					t.Fatalf("item %d: a dated recording (%d) after an undated one", i, it.Ts)
				}
			}
		})
	}
}
