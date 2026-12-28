package hubs

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

func TestNextBroadcasts_EarliestInTimeNotInListOrder(t *testing.T) {
	// The box lists channel by channel: the later airing on the first channel
	// comes before the earlier one on the second.
	events := []webcontrol.EPGEvent{
		{Title: "Tatort", ServiceReference: "a", Start: 5000, Duration: 100},
		{Title: "Tatort", ServiceReference: "b", Start: 2000, Duration: 100},
		{Title: "Tatort", ServiceReference: "c", Start: 500, Duration: 100}, // already running
	}
	got := nextBroadcasts(events, 1000, map[string]string{normalizeTitle("Tatort"): "followed"}, nil, nil)
	if len(got) != 1 || got[0].ServiceReference != "b" || got[0].Start != 2000 {
		t.Fatalf("want the 2000 airing on b, got %+v", got)
	}
}

func TestAddFeedback_RefusalsSayWhy(t *testing.T) {
	h := &Discovery{}
	for _, tc := range []struct{ body, want string }{
		{`{bad`, "JSON"},
		{`{}`, "title is required"},
		{`{"title":"` + strings.Repeat("a", 201) + `"}`, "too long"},
	} {
		rec := httptest.NewRecorder()
		h.addFeedback(rec, httptest.NewRequest("POST", "/", strings.NewReader(tc.body)))
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s: want 400 mentioning %q, got %d %s", tc.body, tc.want, rec.Code, rec.Body.String())
		}
	}
}
