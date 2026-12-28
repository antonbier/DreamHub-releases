package instances

import (
	"context"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/jellyfin"
	"github.com/antonbier/DreamHub/backend/internal/settings"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// SettingsSource reads the two legacy slots from the global settings: the
// first Plex server (plex.*) and the first Jellyfin / Emby server
// (jellyfin.*). Until stage 3 these keys stay the single source of truth.
type SettingsSource struct {
	Settings *settings.Service
	User     store.User
}

// Configs implements Source.
func (s SettingsSource) Configs(ctx context.Context) ([]Config, error) {
	v, err := s.Settings.Values(ctx, s.User)
	if err != nil {
		return nil, err
	}
	var out []Config

	plex := Config{Slot: "plex", Kind: "plex", Secret: v.String(connector.KeyPlexToken),
		PlayOnBox: v.Bool(connector.KeyPlexPlayOnBox), Libraries: idSet(v.String(connector.KeyPlexLibraries))}
	if u := strings.TrimRight(v.String(connector.KeyPlexURL), "/"); u != "" {
		plex.Addresses = []string{u}
		for _, f := range connector.PlexFallbackURLs(v.String(connector.KeyPlexFallbackURLs)) {
			if !has(plex.Addresses, f) {
				plex.Addresses = append(plex.Addresses, f)
			}
		}
	}
	out = append(out, plex)

	jf := Config{Slot: "jellyfin", Kind: "jellyfin", Secret: v.String(connector.KeyJellyfinAPIKey),
		UserID: v.String(connector.KeyJellyfinUserID), PlayOnBox: v.Bool(connector.KeyJellyfinPlayOnBox),
		Libraries: idSet(v.String(connector.KeyJellyfinLibraries))}
	if k := v.String(connector.KeyJellyfinKind); k != "" {
		jf.Dialect = jellyfin.NormalizeKind(k)
	}
	if u := strings.TrimRight(v.String(connector.KeyJellyfinURL), "/"); u != "" {
		jf.Addresses = []string{u}
	}
	out = append(out, jf)
	return out, nil
}

func idSet(raw string) map[string]bool {
	var m map[string]bool
	for _, id := range strings.Split(raw, ",") {
		if id = strings.TrimSpace(id); id != "" {
			if m == nil {
				m = map[string]bool{}
			}
			m[id] = true
		}
	}
	return m
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
