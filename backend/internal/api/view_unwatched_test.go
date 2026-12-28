package api_test

import (
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// The "Not watched yet" tile asks the recordings source for unwatched ones: a
// recording the box's player has a resume point for was started, the rest were
// not (the filter used to be ignored and the tile listed everything).
func TestView_UnwatchedLeavesOutStartedRecordings(t *testing.T) {
	q := `{"source":"media.recordings","query":{"unwatched":true,"limit":20},"timeZone":"Europe/Berlin"}`
	fresh := newEnvWith(t, mock.New()).view(t, q)
	if fresh.Total == 0 {
		t.Fatal("expected recordings nobody started")
	}
	m := mock.New()
	stopped(t, m, bauer, 1800)
	after := newEnvWith(t, m).view(t, q)
	if after.Total != fresh.Total-1 {
		t.Errorf("a started recording is still listed as not watched: %d before, %d after", fresh.Total, after.Total)
	}
}
