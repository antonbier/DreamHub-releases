package hubs

import (
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/netcast"
)

func TestNetcastOffered(t *testing.T) {
	for name, want := range map[string]bool{
		"Kodi IPTV": true, "Vavoo": true, "PlutoTV": true, "Samsung TV Plus": true, "TuneIn": true,
		"FilmPalast": false, "HDFilme": false, "HD-Filme": false, "Serienstream": false,
		"Streamcloud": false, "Streamkiste": false, "Youtube": false, "YouTube": false, " film palast ": false,
	} {
		if got := netcastOffered(name); got != want {
			t.Errorf("netcastOffered(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestNetcastSourceState_SamsungFetchesItselfWhenTheAddonHasNotCached(t *testing.T) {
	s := netcast.Source{ID: netcastSamsungID, MediaType: "api", Fetch: "https://i.mjh.nz/SamsungTVPlus/"}
	if got := netcastSourceState(s, func(string) bool { return false }); got != "fetch" {
		t.Errorf("state without a cache = %q, want fetch", got)
	}
	if got := netcastSourceState(s, func(n string) bool { return n == "netcastserver_"+netcastSamsungID }); got != "ready" {
		t.Errorf("state with the cache = %q, want ready", got)
	}
	s.Fetch = ""
	if got := netcastSourceState(s, func(string) bool { return false }); got != "waiting" {
		t.Errorf("state with no address = %q, want waiting", got)
	}
}
