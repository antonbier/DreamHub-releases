package hubs

import (
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

func noteCodes(v followView) (out []string) {
	for _, n := range v.Notes {
		out = append(out, n.Code)
	}
	return
}

// The notes are derived each time from the rows and the clock; the levels and
// the pause decide whether there are any; a daily series gets the "quiet box"
// note only when SerienRecorder records it and 48 hours (UTC) have passed.
func TestFollowNotesAreDerivedNeverStored(t *testing.T) {
	const day = 86400
	now := int64(1_800_000_000)
	server := index.Row{Instance: "plex-1", Ref: "s", Kind: "series", Title: "Dark", LeafCount: 10, ViewedLeafCount: 7, Poster: "p"}
	box := func(via string, ago int64) index.Row {
		return index.Row{Instance: "box-main", Ref: "b", Kind: "series", AddedAt: now - ago, Box: &index.BoxInfo{Via: via, Certainty: "probable"}}
	}
	f := store.Follow{Level: store.FollowTell}
	cases := []struct {
		name string
		f    store.Follow
		rows []index.Row
		want []string
	}{
		{"unwatched on a server", f, []index.Row{server}, []string{NoteUnwatched}},
		{"all seen", f, []index.Row{{Instance: "plex-1", LeafCount: 3, ViewedLeafCount: 3}}, nil},
		{"remember has no notes", store.Follow{Level: store.FollowRemember}, []index.Row{server}, nil},
		{"paused has no notes", store.Follow{Level: store.FollowTell, Paused: true}, []index.Row{server}, nil},
		{"suggest has the notes of tell", store.Follow{Level: store.FollowSuggest}, []index.Row{server}, []string{NoteUnwatched}},
		{"the entry is gone", f, nil, []string{NoteGone}},
		{"daily, marker, 3 days quiet", store.Follow{Level: store.FollowTell, Daily: true}, []index.Row{box("marker", 3*day)}, []string{NoteBoxQuiet}},
		{"daily, marker, 47 hours is not yet two days", store.Follow{Level: store.FollowTell, Daily: true}, []index.Row{box("marker", 2*day-3600)}, nil},
		{"daily, but no marker records it", store.Follow{Level: store.FollowTell, Daily: true}, []index.Row{box("text", 9*day)}, nil},
		{"not daily: a quiet box says nothing", f, []index.Row{box("marker", 9*day)}, nil},
	}
	for _, c := range cases {
		got := noteCodes(deriveFollow(c.f, c.rows, now))
		if len(got) != len(c.want) || (len(got) > 0 && got[0] != c.want[0]) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	v := deriveFollow(f, []index.Row{server, box("marker", 0)}, now)
	if v.Unwatched != 3 || !v.OnBox || len(v.Sources) != 1 || v.Poster != "p" || v.Notes[0].N != 3 {
		t.Errorf("view %+v", v)
	}
}
