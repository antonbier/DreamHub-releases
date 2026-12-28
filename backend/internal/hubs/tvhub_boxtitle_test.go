package hubs

import "testing"

func TestTVBoxEpisodeTitle(t *testing.T) {
	cases := []struct{ show, name, want string }{
		{"Hafenallee", "Hafenallee - S00E8604 - Auf Herz und Nieren", "Auf Herz und Nieren"},
		{"Law & Order", "Law & Order: S03E04 Titel", "Titel"},
		{"Show", "Show", "Show"},
		{"Show", "Show - S01E02", "S01E02"}, // only the code is left: it stays
		{"Other", "Something else", "Something else"},
		{"", "S01E02 - Name", "Name"},
	}
	for _, c := range cases {
		if got := tvBoxEpisodeTitle(c.show, c.name); got != c.want {
			t.Errorf("tvBoxEpisodeTitle(%q, %q) = %q, want %q", c.show, c.name, got, c.want)
		}
	}
}

func TestTVBoxEpisodeText(t *testing.T) {
	if got := tvBoxEpisodeText("Auf Herz und Nieren", "HFA - S00E8604 - Auf Herz und Nieren", "S00E8604 - Auf Herz und Nieren"); got != "" {
		t.Errorf("a text that only repeats the name stays out, got %q", got)
	}
	long := "Eine ausfuehrliche Beschreibung der Folge, die weit mehr sagt als der Name."
	if got := tvBoxEpisodeText("Auf Herz und Nieren", "x", long); got != long {
		t.Errorf("a real text stays, got %q", got)
	}
}
