package naming

import (
	"errors"
	"reflect"
	"testing"
)

func TestPresetsAreValidSchemes(t *testing.T) {
	ids := map[string]bool{}
	for _, p := range Presets {
		if ids[p.ID] {
			t.Errorf("preset %q twice", p.ID)
		}
		ids[p.ID] = true
		if errs := p.Templates.Check(); errs != nil {
			t.Errorf("preset %q: %v", p.ID, errs)
		}
	}
	for _, id := range []string{"default", "plex", "jellyfin", "kodi", "ams"} {
		if !ids[id] {
			t.Errorf("preset %q missing", id)
		}
	}
}

func TestPresetsRenderTheExamples(t *testing.T) {
	ep, film := Examples[0], Examples[1]
	tests := []struct {
		id                                     string
		epName, epFolder, filmName, filmFolder string
	}{
		{"default", "Bones - S03E07 - Der Mann im Keller", "", "Heat (1995)", ""},
		{"plex", "Bones - s03e07 - Der Mann im Keller", "Bones (2005) {tvdb-75682}/Season 03", "Heat (1995)", "Heat (1995) {tmdb-949}"},
		{"jellyfin", "Bones - S03E07 - Der Mann im Keller", "Bones (2005) [tmdbid-1911]/Season 03", "Heat (1995)", "Heat (1995) [tmdbid-949]"},
		{"kodi", "Bones S03E07 - Der Mann im Keller", "Bones (2005)/Season 03", "Heat (1995)", "Heat (1995)"},
		{"ams", "Bones - S03E07 - Der Mann im Keller", "Bones", "Heat (1995)", ""},
	}
	for _, tt := range tests {
		var ts Templates
		for _, p := range Presets {
			if p.ID == tt.id {
				ts = p.Templates
			}
		}
		if got := ts.Render(ep.Fields, ep.Extra); got != tt.epName {
			t.Errorf("%s episode %q, want %q", tt.id, got, tt.epName)
		}
		if got := ts.Folder(ep.Fields, ep.Extra); got != tt.epFolder {
			t.Errorf("%s episode folder %q, want %q", tt.id, got, tt.epFolder)
		}
		if got := ts.Render(film.Fields, film.Extra); got != tt.filmName {
			t.Errorf("%s film %q, want %q", tt.id, got, tt.filmName)
		}
		if got := ts.Folder(film.Fields, film.Extra); got != tt.filmFolder {
			t.Errorf("%s film folder %q, want %q", tt.id, got, tt.filmFolder)
		}
	}
}

func TestKodiPresetFolderIsKodisShowFolder(t *testing.T) {
	ts := Templates{Movie: KodiMovieTemplate, Episode: KodiEpisodeTemplate, FolderEpisode: KodiFolderEpisode}
	folder := "/media/hdd/movie/" + ts.Folder(Examples[0].Fields, Examples[0].Extra)
	if got := KodiShowFolder(folder); got != "/media/hdd/movie/Bones (2005)" {
		t.Errorf("tvshow.nfo goes to %q", got)
	}
}

func TestTemplatesCheck(t *testing.T) {
	tests := []struct {
		name string
		ts   Templates
		want map[string]error
	}{
		{"all fine", Templates{Movie: "{title}", Episode: "{title} {episode}", FolderEpisode: "{title}"}, nil},
		{"each wrong", Templates{Movie: "{year}", Episode: "{title}", FolderMovie: "../x", FolderEpisode: "{nope}"}, map[string]error{
			SchemeMovie: ErrTemplateNoTitle, SchemeEpisode: ErrTemplateNoEpisode, SchemeFolderMovie: ErrFolderTemplate, SchemeFolderEpisode: ErrTemplatePlaceholder,
		}},
		{"brackets", Templates{Movie: "{title}[ (", Episode: "{title} {episode}"}, map[string]error{SchemeMovie: ErrTemplateSyntax}},
	}
	for _, tt := range tests {
		got := tt.ts.Check()
		if len(got) != len(tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
			continue
		}
		for k, err := range tt.want {
			if !errors.Is(got[k], err) {
				t.Errorf("%s: %s = %v, want %v", tt.name, k, got[k], err)
			}
		}
	}
}

func TestPickSamples(t *testing.T) {
	ep := func(title string) Fields { return Fields{Title: title, Season: 1, Episode: 1} }
	film := func(title string) Fields { return Fields{Title: title} }
	tests := []struct {
		name string
		recs []Fields
		n    int
		want []int
	}{
		{"none", nil, 5, []int{}},
		{"fewer than n", []Fields{ep("A"), film("B")}, 5, []int{0, 1}},
		{"films and episodes in turn", []Fields{ep("A"), ep("B"), ep("C"), ep("D"), film("F"), film("G"), ep("E")}, 5, []int{0, 1, 2, 4, 5}},
		{"newest is a film", []Fields{film("F"), ep("A"), ep("B"), ep("C"), ep("D")}, 3, []int{0, 1, 2}},
		{"different titles first", []Fields{ep("A"), ep("A"), ep("A"), ep("B"), film("F")}, 3, []int{0, 3, 4}},
		{"repeats fill up", []Fields{ep("A"), ep("A"), ep("A"), film("F")}, 3, []int{0, 1, 3}},
		{"only one kind", []Fields{film("A"), film("B"), film("C")}, 2, []int{0, 1}},
		{"n zero", []Fields{film("A")}, 0, nil},
	}
	for _, tt := range tests {
		got := PickSamples(tt.recs, tt.n)
		if tt.want == nil {
			if got != nil {
				t.Errorf("%s: %v", tt.name, got)
			}
			continue
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}

// Emby writes the tag with an equals sign (J1b: IDTag); an unknown id leaves
// the tag, and its brackets, out.
func TestJellyfinPresetDialects(t *testing.T) {
	var ts Templates
	for _, p := range Presets {
		if p.ID == "jellyfin" {
			ts = p.Templates
		}
	}
	film := Examples[1]
	film.Extra.Emby = true
	if got := ts.Folder(film.Fields, film.Extra); got != "Heat (1995) [tmdbid=949]" {
		t.Errorf("Emby: %q", got)
	}
	film.Extra.TMDBID = 0
	if got := ts.Folder(film.Fields, film.Extra); got != "Heat (1995)" {
		t.Errorf("unknown id: %q", got)
	}
	if !ts.UsesShowFacts() {
		t.Error("the tag needs the database's ids")
	}
	if got := Sanitize("Heat (1995) [tmdbid=949]"); got != "Heat (1995) [tmdbid=949]" {
		t.Errorf("a name keeps its brackets and equals sign: %q", got)
	}
}
