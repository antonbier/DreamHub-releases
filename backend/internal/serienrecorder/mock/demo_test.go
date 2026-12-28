package mock

import (
	"context"
	"strings"
	"testing"
)

// The demo's upcoming episodes name no real channel or series.
func TestDemoUpcomingEpisodesAreInvented(t *testing.T) {
	c := &Client{Demo: true}
	list, err := c.UpcomingEpisodes(context.Background())
	if err != nil || len(list) < 3 {
		t.Fatalf("%v %v", list, err)
	}
	for _, e := range list {
		for _, s := range []string{e.Series, e.Title, e.Channel} {
			for _, bad := range []string{"RTL", "Das Erste", "Tatort"} {
				if strings.Contains(s, bad) {
					t.Errorf("%q shows %q", s, bad)
				}
			}
		}
	}
	plain, _ := (&Client{}).UpcomingEpisodes(context.Background())
	if plain[2].Series != "Tatort" {
		t.Error("the default mock changed")
	}
}
