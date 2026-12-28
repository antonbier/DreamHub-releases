package hubs

import (
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/library/index"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// W38: a title only the box has carries the box's own entry, so the card can open it.
func TestDeriveWatchKeepsTheBoxEntryWhenNoServerHasTheTitle(t *testing.T) {
	rows := []index.Row{{Instance: "box-main", Ref: "rec-5"}}
	v := deriveWatch(store.Watch{TitleKey: "film:tmdb:5"}, rows)
	if !v.OnBox || v.Where != nil || v.Box == nil || v.Box.Ref != "rec-5" || v.Box.Instance != "box-main" {
		t.Fatalf("%+v", v)
	}
	both := deriveWatch(store.Watch{TitleKey: "k"}, []index.Row{{Instance: "plex-1", Ref: "r1"}, {Instance: "box-main", Ref: "rec-5"}})
	if both.Where == nil || both.Where.Ref != "r1" {
		t.Errorf("a server still comes first: %+v", both)
	}
}
