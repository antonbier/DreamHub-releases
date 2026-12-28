package instances

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// The slots are built from the legacy settings keys exactly as the old hubs
// read them: main address first, fallbacks after it without repeats, the
// library selection as a set, the dialect only when the settings name one.
func TestSettingsSourceBuildsTheLegacySlots(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	user, err := st.EnsureDefaultUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	reg := settings.NewRegistry()
	for _, s := range []settings.Section{connector.Plex{}.Settings()[0], connector.Jellyfin{}.Settings()[0]} {
		if err := reg.Register(s); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := settings.NewService(ctx, st, reg)
	if err != nil {
		t.Fatal(err)
	}
	set := func(k string, v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	err = svc.Update(ctx, user, map[string]json.RawMessage{
		connector.KeyPlexURL: set("", "http://lan:32400/"), connector.KeyPlexToken: set("", "tok"),
		connector.KeyPlexFallbackURLs: set("", "https://pub.example, http://lan:32400"),
		connector.KeyPlexLibraries:    set("", "1, 3"),
		connector.KeyJellyfinURL:      set("", "http://jf:8096"), connector.KeyJellyfinAPIKey: set("", "key"),
		connector.KeyJellyfinUserID: set("", "0123456789abcdef0123456789abcdef"), connector.KeyJellyfinKind: set("", "emby"),
	})
	if err != nil {
		t.Fatal(err)
	}
	cfgs, err := SettingsSource{Settings: svc, User: user}.Configs(ctx)
	if err != nil || len(cfgs) != 2 {
		t.Fatalf("%+v %v", cfgs, err)
	}
	p, j := cfgs[0], cfgs[1]
	if p.Slot != "plex" || len(p.Addresses) != 2 || p.Addresses[0] != "http://lan:32400" || p.Addresses[1] != "https://pub.example" ||
		p.Secret != "tok" || !p.Libraries["1"] || !p.Libraries["3"] || !p.Configured() {
		t.Fatalf("%+v", p)
	}
	if j.Slot != "jellyfin" || j.Dialect != "emby" || j.UserID != "0123456789abcdef0123456789abcdef" || len(j.Addresses) != 1 || !j.Configured() {
		t.Fatalf("%+v", j)
	}
}
