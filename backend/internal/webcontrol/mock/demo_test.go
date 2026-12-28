package mock

import (
	"context"
	"strings"
	"testing"
)

func TestDemoData(t *testing.T) {
	c := New()
	before, _ := c.MovieDir(context.Background(), Root)
	c.AddDemoData()
	after, _ := c.MovieDir(context.Background(), Root)
	if len(after.Movies) <= len(before.Movies) || len(after.Subfolders) < 2 {
		t.Fatalf("recordings %d → %d, folders %v", len(before.Movies), len(after.Movies), after.Subfolders)
	}
	sub, _ := c.MovieDir(context.Background(), Root+"Coast Inspector/")
	if len(sub.Movies) != 3 || sub.Movies[0].Time == 0 || sub.Movies[0].FileSize < 1e9 || !strings.Contains(sub.Movies[0].Title, "Coast Inspector") {
		t.Errorf("series folder: %+v", sub.Movies)
	}
	ev, _ := c.EPGMulti(context.Background(), "", at(0, 0), at(23, 59))
	seen := map[int64]bool{}
	for _, e := range ev {
		if seen[e.ID] {
			t.Fatalf("event id used twice: %d", e.ID)
		}
		seen[e.ID] = true
		if e.Start+e.Duration > at(24, 0)+3600 || e.Duration <= 0 {
			t.Errorf("odd event %+v", e)
		}
	}
	if len(ev) < 30 {
		t.Errorf("only %d events", len(ev))
	}
	// The default mock stays as the tests expect it.
	if plain, _ := New().MovieDir(context.Background(), Root); len(plain.Movies) != len(before.Movies) {
		t.Error("the default mock changed")
	}
}

// The demo shows invented channels and programmes and no disk model.
func TestDemoDataShowsNoRealNames(t *testing.T) {
	c := New()
	c.AddDemoData()
	ctx := context.Background()
	banned := []string{"RTL", "Das Erste", "zdf", "ZDF", "Tatort", "stern", "heute-show", "Rookie", "Bones", "Undercover", "Explosiv", "ST2000"}
	var seen []string
	ev, _ := c.EPGMulti(ctx, "", at(0, 0), at(24, 0)+86400)
	for _, e := range ev {
		seen = append(seen, e.ServiceName, e.Title)
	}
	for _, tm := range c.timers {
		seen = append(seen, tm.ServiceName, tm.Name)
	}
	fav, _ := c.Services(ctx, "1:7:1:0:0:0:0:0:0:0:FROM BOUQUET \"userbouquet.favourites.tv\" ORDER BY bouquet")
	for _, s := range fav {
		seen = append(seen, s.ServiceName)
	}
	di, _ := c.DeviceInfo(ctx)
	for _, h := range di.HDDs {
		seen = append(seen, h.Model)
	}
	dir, _ := c.MovieDir(ctx, Root)
	for _, m := range dir.Movies {
		seen = append(seen, m.Title, m.ServiceName)
	}
	if len(ev) < 30 || len(fav) < 5 {
		t.Fatalf("demo too thin: %d events, %d channels", len(ev), len(fav))
	}
	for _, s := range seen {
		for _, b := range banned {
			if strings.Contains(s, b) {
				t.Errorf("%q shows %q", s, b)
			}
		}
	}
}
