package naming

import (
	"strings"
	"testing"
)

func TestFromMetadata(t *testing.T) {
	cases := []struct {
		name, title, desc string
		folders           []string
		want              Fields
		file              string
	}{
		{
			// A SerienRecorder recording (daily soap, absolute numbering).
			"serienrecorder episode",
			"Hafenallee - S00E8614 - Trugbild", "S00E8614 - Trugbild",
			[]string{"Season 0", "Hafenallee (1999)"},
			Fields{Title: "Hafenallee", Season: 0, Episode: 8614, EpisodeTitle: "Trugbild"},
			"Hafenallee - S00E8614 - Trugbild",
		},
		{
			"film in a (year) folder",
			"Heat", "Thriller, USA 1995",
			[]string{"Heat (1995)", "Deutsch", "Film"},
			Fields{Title: "Heat", Year: 1995},
			"Heat (1995)",
		},
		{
			"plain broadcast with a colon",
			"Tatort: Borowski und das Haus am Meer", "Krimi",
			[]string{"movie"},
			Fields{Title: "Tatort: Borowski und das Haus am Meer"},
			"Tatort - Borowski und das Haus am Meer",
		},
		{
			"episode number only in the description",
			"Die Kanzlei", "S01E07 - Der Fall Richter. Isa und Markus…",
			nil,
			Fields{Title: "Die Kanzlei", Season: 1, Episode: 7, EpisodeTitle: "Der Fall Richter"},
			"Die Kanzlei - S01E07 - Der Fall Richter",
		},
		{
			// Real recording on the reference box: no title in its .meta, so
			// the box's own file name is the title.
			"title is the box's file name",
			"20230409 2142 - SRF zwei HD - Last Orbit - Aufbruch zum Mars", "",
			[]string{"movie"},
			Fields{Title: "Last Orbit - Aufbruch zum Mars"},
			"Last Orbit - Aufbruch zum Mars",
		},
		{
			"file name with the box's underscores",
			"20230921 0052 - ProSieben - Unmasked_ Wie gefährlich ist Fotoapp_", "",
			nil,
			Fields{Title: "Unmasked - Wie gefährlich ist Fotoapp"},
			"Unmasked - Wie gefährlich ist Fotoapp",
		},
		{
			"a title that only looks a little like it stays",
			"2001 - Odyssee im Weltraum", "",
			nil,
			Fields{Title: "2001 - Odyssee im Weltraum"},
			"2001 - Odyssee im Weltraum",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := FromMetadata(c.title, c.desc, c.folders)
			if got != c.want {
				t.Errorf("FromMetadata = %+v, want %+v", got, c.want)
			}
			if name := got.FileName(); name != c.file {
				t.Errorf("FileName = %q, want %q", name, c.file)
			}
		})
	}
}

func TestSanitize(t *testing.T) {
	for in, want := range map[string]string{
		`AC/DC: Live "Wembley" <1986>?`: "AC-DC - Live Wembley 1986",
		"  too   many  spaces  ":        "too many spaces",
		"line\nbreak\ttab\x07bell":      "line break tabbell",
		"...dots and dashes - ":         "dots and dashes",
	} {
		if got := Sanitize(in); got != want {
			t.Errorf("Sanitize(%q) = %q, want %q", in, got, want)
		}
	}
	long := Sanitize(strings.Repeat("ä", 300))
	if len(long) > maxBytes {
		t.Errorf("Sanitize must cut to %d bytes, got %d", maxBytes, len(long))
	}
}

func TestValid(t *testing.T) {
	if !(Fields{Title: "Heat", Year: 1995}).Valid() {
		t.Error("a normal film is valid")
	}
	for _, f := range []Fields{{}, {Title: "X", Year: 20}, {Title: "X", Season: -1}, {Title: strings.Repeat("x", 151)}} {
		if f.Valid() {
			t.Errorf("%+v should be invalid", f)
		}
	}
}

func TestTitleFromFileName(t *testing.T) {
	for in, want := range map[string]struct {
		title string
		ok    bool
	}{
		"20230921 0052 - ProSieben - Unmasked_ Fotoapp_": {"Unmasked - Fotoapp", true},
		"20231101 2015 - ARD-alpha - Planet Wissen":       {"Planet Wissen", true},
		"20231101 1800 - n-tv - Die Reportage - Teil 2":   {"Die Reportage - Teil 2", true},
		"Tatort":         {"Tatort", false},
		"2001 - Odyssee": {"2001 - Odyssee", false},
	} {
		if got, ok := TitleFromFileName(in); got != want.title || ok != want.ok {
			t.Errorf("%q: got %q, %v", in, got, ok)
		}
	}
}

func TestRenderCheckedSaysWhenANameWasCut(t *testing.T) {
	ts := Templates{Movie: DefaultMovieTemplate, Episode: "{title}-----------😀 S{season:02}E{episode:02}"}
	short, cut := ts.RenderChecked(Fields{Title: "Show", Season: 1, Episode: 2}, Extra{})
	if cut || short != "Show-----------😀 S01E02" {
		t.Errorf("a short name is not cut: %q %v", short, cut)
	}
	long := strings.Repeat("界", 63) // 189 bytes
	name, cut := ts.RenderChecked(Fields{Title: long, Season: 1, Episode: 2}, Extra{})
	if !cut || strings.Contains(name, "S01E02") {
		t.Errorf("a cut name says so: %q %v", name, cut)
	}
	def := Templates{Movie: DefaultMovieTemplate, Episode: DefaultEpisodeTemplate}
	if _, cut := def.RenderChecked(Fields{Title: strings.Repeat("a", 196), Year: 2023}, Extra{}); !cut {
		t.Error("the year was cut off a long film title")
	}
	// A long name that was not cut (196 bytes) is fine.
	if _, cut := def.RenderChecked(Fields{Title: strings.Repeat("a", 196)}, Extra{}); cut {
		t.Error("196 bytes need no cut")
	}
}
