package hubs

import (
	"context"

	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/naming"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/titles"
)

// SeriesGuide is the episode list of a series from the metadata sources, for
// the library's season grid (docs/PLAN_LIBRARY.md, decision 15): the first
// source that knows the series answers — TMDB, then TVmaze — and every source
// that was asked says how it went, so the page can tell what a connection
// would add. It reuses the matches and caches of the rename's recognition.

// Statuses of a guide source.
const (
	GuideUsed         = "used"          // its list is the one shown
	GuideNotConnected = "not_connected" // no key, or switched off
	GuideNotFound     = "not_found"     // asked, did not know the series
	GuideSkipped      = "skipped"       // a source before it already answered
)

// EpisodeGuideSource is one source of the chain and how it went.
type EpisodeGuideSource struct {
	Name   string `json:"name"` // tmdb | tvmaze
	Status string `json:"status"`
}

// EpisodeGuide is the answer: the list of the first source that had one.
type EpisodeGuide struct {
	Source   string
	Episodes []naming.EpisodeInfo
	Sources  []EpisodeGuideSource
}

// SeriesGuides gives the library its episode lists. Media implements it.
type SeriesGuides interface {
	SeriesGuide(ctx context.Context, user store.User, title string) EpisodeGuide
}

// SeriesGuide implements SeriesGuides over TMDB and TVmaze.
func (h *Media) SeriesGuide(ctx context.Context, user store.User, title string) EpisodeGuide {
	var g EpisodeGuide
	if h.Settings == nil || h.Store == nil {
		return g
	}
	v, err := h.Settings.Values(ctx, user)
	if err != nil {
		return g
	}
	key := titles.Normalize(title)
	step := func(name string, on bool, ask func() *showGuide) {
		s := EpisodeGuideSource{Name: name}
		switch {
		case g.Source != "":
			s.Status = GuideSkipped
		case !on || key == "":
			s.Status = GuideNotConnected
		default:
			if sg := ask(); sg != nil && len(sg.eps) > 0 {
				s.Status, g.Source, g.Episodes = GuideUsed, name, sg.eps
			} else {
				s.Status = GuideNotFound
			}
		}
		g.Sources = append(g.Sources, s)
	}
	tmdbKey := v.String(connector.KeyTMDBAPIKey)
	step(SourceTMDB, tmdbKey != "" && h.TMDB != nil, func() *showGuide {
		return h.tmdbGuide(ctx, key, tmdbKey, tmdbLanguage(v), title)
	})
	step(SourceTVmaze, h.TVmaze != nil && v.Bool(connector.KeyTVmazeEnabled), func() *showGuide {
		return h.tvmazeGuide(ctx, key, title)
	})
	return g
}
