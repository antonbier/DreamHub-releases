package api_test

import (
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// Two streams of one kind share their first ten reference fields (the address
// follows). The list check used to take them for one channel: the second was
// "a duplicate", the rest were never looked at, so a bouquet full of streams
// without a picon read "every channel has a logo".
func TestChannels_CheckLooksAtEveryStreamOfABouquet(t *testing.T) {
	e := newEnvWith(t, mock.New())
	_, before := entryBouquet(t, e, "Streams")
	if len(before.Entries) < 2 {
		t.Fatalf("entries: %+v", before.Entries)
	}
	var check struct {
		Issues []struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		} `json:"issues"`
	}
	e.json(t, "GET", "/api/v1/channels/check", "", nil, 200, &check)
	noPicon := map[string]bool{}
	for _, i := range check.Issues {
		switch {
		case i.Kind == "noPicon":
			noPicon[i.Name] = true
		case (i.Kind == "duplicate" || i.Kind == "gone" || i.Kind == "noEpg") && (i.Name == "Cam" || i.Name == "Das Erste"):
			t.Errorf("a stream is not a %s: %+v", i.Kind, i)
		}
	}
	if !noPicon["Cam"] || !noPicon["Das Erste"] {
		t.Fatalf("both streams have no picon and must be reported: %+v", check.Issues)
	}
}
