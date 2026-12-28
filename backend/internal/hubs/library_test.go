package hubs

import (
	"context"
	"testing"
)

type fakeLibrary map[string]bool

func (f fakeLibrary) InLibrary(context.Context) func(string) bool {
	return func(t string) bool { return f[t] }
}

// The "already in your library" check across servers: with one, with both,
// with none, with a server that is not set up (nil, or a nil hub).
func TestLibraries_OneBothNone(t *testing.T) {
	ctx := context.Background()
	plex, jf := fakeLibrary{"Das Boot": true}, fakeLibrary{"Metropolis": true}
	cases := []struct {
		name string
		ls   Libraries
		want map[string]bool
	}{
		{"plex only", Libraries{plex, nil}, map[string]bool{"Das Boot": true, "Metropolis": false}},
		{"jellyfin only", Libraries{nil, jf}, map[string]bool{"Das Boot": false, "Metropolis": true}},
		{"both", Libraries{plex, jf}, map[string]bool{"Das Boot": true, "Metropolis": true, "Heat": false}},
		{"none", Libraries{nil, nil}, map[string]bool{"Das Boot": false}},
		{"hubs not built", Libraries{(*Plex)(nil), (*Jellyfin)(nil)}, map[string]bool{"Das Boot": false}},
		{"empty", nil, map[string]bool{"Das Boot": false}},
	}
	for _, c := range cases {
		check := c.ls.InLibrary(ctx)
		for title, want := range c.want {
			if got := check(title); got != want {
				t.Errorf("%s: %q = %v, want %v", c.name, title, got, want)
			}
		}
	}
}
