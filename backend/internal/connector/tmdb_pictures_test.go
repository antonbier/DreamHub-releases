package connector

import (
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/settings"
)

func TestTMDBPicturesOn(t *testing.T) {
	cases := []struct {
		name string
		v    settings.Values
		want bool
	}{
		{"new setup: no key, untouched", settings.Values{KeyTMDBPictures: "auto", KeyTMDBEnrich: true}, true},
		{"a key with enrichment on", settings.Values{KeyTMDBPictures: "auto", KeyTMDBAPIKey: "k", KeyTMDBEnrich: true}, true},
		{"enrichment switched off before", settings.Values{KeyTMDBPictures: "auto", KeyTMDBAPIKey: "k"}, false},
		{"explicit off beats a key", settings.Values{KeyTMDBPictures: "off", KeyTMDBAPIKey: "k", KeyTMDBEnrich: true}, false},
		{"explicit on needs no key", settings.Values{KeyTMDBPictures: "on"}, true},
	}
	for _, c := range cases {
		if got := TMDBPicturesOn(c.v); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
