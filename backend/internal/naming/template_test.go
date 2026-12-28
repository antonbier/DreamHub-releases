package naming

import (
	"errors"
	"testing"
	"time"
)

func TestTemplates_DefaultsMatchFileName(t *testing.T) {
	def := Templates{Movie: DefaultMovieTemplate, Episode: DefaultEpisodeTemplate}
	for _, f := range []Fields{
		{Title: "Lucky Rich", Year: 2018},
		{Title: "Lucky Rich"},
		{Title: "Tatort", Season: 2026, Episode: 31, EpisodeTitle: "Borowski und der gute Mensch"},
		{Title: "Die Kanzlei", Season: 1, Episode: 7},
		{Title: "Film: Der Anfang", Year: 1999},
	} {
		if got, want := def.Render(f, Extra{}), f.FileName(); got != want {
			t.Errorf("%+v: template %q, FileName %q", f, got, want)
		}
	}
}

func TestTemplates_CustomSchemes(t *testing.T) {
	day := time.Date(2026, 9, 20, 20, 15, 0, 0, time.UTC)
	ts := Templates{
		Movie:   "{title}[ - {year}][ - {channel}]",
		Episode: "{title} {season}x{episode:03}[ ({date})]",
	}
	if got := ts.Render(Fields{Title: "Heat", Year: 1995}, Extra{Channel: "ARD"}); got != "Heat - 1995 - ARD" {
		t.Errorf("movie: %q", got)
	}
	if got := ts.Render(Fields{Title: "Heat"}, Extra{}); got != "Heat" {
		t.Errorf("empty optional parts are dropped: %q", got)
	}
	if got := ts.Render(Fields{Title: "Bones", Season: 3, Episode: 7}, Extra{Date: day}); got != "Bones 3x007 (2026-09-20)" {
		t.Errorf("episode: %q", got)
	}
	// A broken template falls back to the default instead of producing a
	// broken name.
	bad := Templates{Movie: "{title", Episode: "{title}"}
	if got := bad.Render(Fields{Title: "Heat", Year: 1995}, Extra{}); got != "Heat (1995)" {
		t.Errorf("fallback: %q", got)
	}
}

func TestCheckTemplate(t *testing.T) {
	for tpl, want := range map[string]error{
		"{title}[ ({year})]":        ErrTemplateNoEpisode, // as an episode template
		"{title} - {episode:02}":    nil,
		"[{title}] - {episode}":     ErrTemplateNoTitle,
		"{year}":                    ErrTemplateNoTitle,
		"{title} {nope}":            ErrTemplatePlaceholder,
		"{title} {title:02}":        ErrTemplatePlaceholder,
		"{title} [[{year}]]":        ErrTemplateSyntax,
		"{title} ({year} {episode}": nil, // a lone "(" is just text
		"{title} [({year})":         ErrTemplateSyntax,
		"{title}/{year}":            ErrTemplateSlash,
		"{title} S{season}":         ErrTemplateNoEpisode,
	} {
		if err := CheckTemplate(tpl, true); !errors.Is(err, want) {
			if !(want == nil && err == nil) {
				t.Errorf("%q: want %v, got %v", tpl, want, err)
			}
		}
	}
	if err := CheckTemplate("{title}[ ({year})]", false); err != nil {
		t.Errorf("a movie template needs no {episode}: %v", err)
	}
}

func TestFolderTemplates(t *testing.T) {
	ep := Fields{Title: "FBI: Most Wanted", Season: 5, Episode: 7}
	if got := RenderFolder("{title}/Staffel {season:02}", ep, Extra{}); got != "FBI - Most Wanted/Staffel 05" {
		t.Errorf("episode folder: %q", got)
	}
	if got := RenderFolder("Filme/[{year}]", Fields{Title: "Heat"}, Extra{}); got != "Filme" {
		t.Errorf("an empty optional segment is left out: %q", got)
	}
	if RenderFolder("", ep, Extra{}) != "" {
		t.Error("an empty scheme means no move")
	}
	for tpl, bad := range map[string]bool{
		"{title}/Staffel {season}": false,
		"/etc":                     true,
		"{title}/../x":             true,
		"a//b":                     true,
		"a\\b":                     true,
		"{title}/{nope}":           true,
		"":                         false,
	} {
		if err := CheckFolderTemplate(tpl); (err != nil) != bad {
			t.Errorf("CheckFolderTemplate(%q) = %v", tpl, err)
		}
	}
	if got := RenderFolder("{title}", Fields{Title: ".."}, Extra{}); got != "" {
		t.Errorf("a title can't climb out: %q", got)
	}
}

func plexTemplates() Templates {
	return Templates{Movie: PlexMovieTemplate, Episode: PlexEpisodeTemplate, FolderMovie: PlexFolderMovie, FolderEpisode: PlexFolderEpisode}
}

func TestPlexPreset(t *testing.T) {
	ts := plexTemplates()
	for _, tpl := range []string{PlexMovieTemplate, PlexEpisodeTemplate, PlexFolderMovie, PlexFolderEpisode} {
		var err error
		switch tpl {
		case PlexFolderMovie, PlexFolderEpisode:
			err = CheckFolderTemplate(tpl)
		default:
			err = CheckTemplate(tpl, tpl == PlexEpisodeTemplate)
		}
		if err != nil {
			t.Errorf("%q: %v", tpl, err)
		}
	}
	ep := Fields{Title: "Bones", Season: 3, Episode: 7, EpisodeTitle: "Der Mann im Keller"}
	x := Extra{ShowYear: 2005, TVDBID: 75682, TMDBID: 1911}
	if got, want := ts.Render(ep, x), "Bones - s03e07 - Der Mann im Keller"; got != want {
		t.Errorf("episode name %q, want %q", got, want)
	}
	if got, want := ts.Folder(ep, x), "Bones (2005) {tvdb-75682}/Season 03"; got != want {
		t.Errorf("episode folder %q, want %q", got, want)
	}
	// Nothing known beyond the title: no empty brackets, no dangling tag.
	if got, want := ts.Folder(ep, Extra{}), "Bones/Season 03"; got != want {
		t.Errorf("bare folder %q, want %q", got, want)
	}
	film := Fields{Title: "Heat", Year: 1995}
	if got, want := ts.Folder(film, Extra{TMDBID: 949}), "Heat (1995) {tmdb-949}"; got != want {
		t.Errorf("film folder %q, want %q", got, want)
	}
	if got, want := ts.Render(film, Extra{}), "Heat (1995)"; got != want {
		t.Errorf("film name %q, want %q", got, want)
	}
}

func TestPlexSpecialIsSeasonZero(t *testing.T) {
	ts := plexTemplates()
	sp := Fields{Title: "Bones", Season: 0, Episode: 2, EpisodeTitle: "Making of"}
	if got, want := ts.Folder(sp, Extra{}), "Bones/Season 00"; got != want {
		t.Errorf("special folder %q, want %q", got, want)
	}
	if got, want := ts.Render(sp, Extra{}), "Bones - s00e02 - Making of"; got != want {
		t.Errorf("special name %q, want %q", got, want)
	}
	// A film has no season: the placeholder stays empty there.
	if got := value("season", 2, Fields{Title: "Heat"}, Extra{}); got != "" {
		t.Errorf("film season %q", got)
	}
}

func TestUsesShowFacts(t *testing.T) {
	if (Templates{Movie: DefaultMovieTemplate, Episode: DefaultEpisodeTemplate}).UsesShowFacts() {
		t.Error("the defaults need no database")
	}
	if !plexTemplates().UsesShowFacts() {
		t.Error("the Plex preset uses id tags")
	}
	if !(Templates{Episode: "{title} ({year}) {episode}"}).UsesShowFacts() {
		t.Error("an episode scheme with {year} needs the show's year")
	}
}
