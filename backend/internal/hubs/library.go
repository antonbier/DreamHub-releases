package hubs

import "context"

// Library is the one door the guide and the recommendations use to ask
// "is this film already in a connected library" (#32), whichever server
// answers: Plex and Jellyfin / Emby both implement it, from their own cache.
type Library interface {
	InLibrary(ctx context.Context) func(title string) bool
}

// Libraries asks every library in turn; a title counts when any has it. A
// nil entry (a server not set up) is skipped.
type Libraries []Library

func (ls Libraries) InLibrary(ctx context.Context) func(title string) bool {
	var checks []func(string) bool
	for _, l := range ls {
		if l == nil {
			continue
		}
		checks = append(checks, l.InLibrary(ctx))
	}
	return func(title string) bool {
		for _, c := range checks {
			if c(title) {
				return true
			}
		}
		return false
	}
}
