package naming

import (
	"testing"
	"time"
)

func TestMatchEpisode(t *testing.T) {
	eps := []EpisodeInfo{
		{Season: 1, Number: 1, Name: "Die Festung", AirDate: "2023-10-05"},
		{Season: 1, Number: 2, Name: "Der erste Verrat", AirDate: "2023-10-12"},
		{Season: 1, Number: 3, Name: "Misstrauen", AirDate: "2023-10-19"},
		{Season: 2, Number: 1, Name: "Neue Runde", AirDate: "2024-10-03"},
		{Season: 2, Number: 2, Name: "Das Finale", AirDate: "2024-10-10"},
		{Season: 3, Number: 2, Name: "Folge 2", AirDate: ""},
	}
	day := func(s string) time.Time {
		d, _ := time.ParseInLocation("2006-01-02", s, time.Local)
		return d
	}
	tests := []struct {
		name  string
		rec   Recording
		level MatchLevel
		want  string // "S01E02" of the match
		why   string
		cands int
	}{
		{"subtitle equals the title", Recording{Title: "Die Täuscher: Der erste Verrat"}, MatchExact, "S01E02", ReasonTitle, 0},
		{"first sentence of the text", Recording{Title: "Die Täuscher", Description: "Misstrauen. Die Gruppe zerfällt."}, MatchExact, "S01E03", ReasonTitle, 0},
		{"season and number in the text", Recording{Title: "Die Täuscher", Description: "Staffel 2, Folge 1: es geht weiter."}, MatchExact, "S02E01", ReasonNumber, 0},
		{"title inside the text", Recording{Title: "Die Täuscher", Description: "Heute: Das Finale der Staffel mit Überraschungen."}, MatchClear, "S02E02", ReasonTitle, 0},
		{"another title inside the text", Recording{Title: "Die Täuscher", Description: "Es gibt eine neue Runde"}, MatchClear, "S02E01", ReasonTitle, 0},
		{"number unique in the list", Recording{Title: "Die Täuscher", Description: "Folge 3 von 8"}, MatchClear, "S01E03", ReasonNumber, 0},
		{"number in two seasons, the day decides", Recording{Title: "Die Täuscher", Description: "Folge 2", Aired: day("2024-10-10")}, MatchClear, "S02E02", ReasonNumber, 0},
		{"number in two seasons, no day", Recording{Title: "Die Täuscher", Description: "Folge 2"}, MatchNone, "", "", 3},
		{"the broadcast day", Recording{Title: "Die Täuscher", Aired: day("2023-10-12")}, MatchClear, "S01E02", ReasonDate, 0},
		{"a day that aired nothing", Recording{Title: "Die Täuscher", Aired: day("2025-01-01")}, MatchNone, "", "", 0},
		{"nothing to go by", Recording{Title: "Die Täuscher"}, MatchNone, "", "", 0},
		{"the part of a two-part story is no episode number", Recording{Title: "Die Täuscher", Description: "Der Fall geht weiter, Teil 3"}, MatchNone, "", "", 0},
		{"generic title is no clue", Recording{Title: "Die Täuscher", Description: "Folge 2 der dritten Staffel"}, MatchNone, "", "", 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := MatchEpisode("Die Täuscher", tt.rec, eps)
			code := ""
			if got.Level != MatchNone {
				code = (Fields{Season: got.Episode.Season, Episode: got.Episode.Number}).FileName()
				code = code[len(code)-6:]
			}
			if got.Level != tt.level || code != tt.want || got.Reason != tt.why || len(got.Candidates) != tt.cands {
				t.Errorf("got %+v (%s), want %s %s %s with %d candidates", got, code, tt.level, tt.want, tt.why, tt.cands)
			}
		})
	}
}

func TestMatchEpisodeAmbiguousTitles(t *testing.T) {
	// Two episodes of one name are not told apart by it — the broadcast day
	// would, but a match by title alone is not guessed.
	eps := []EpisodeInfo{{Season: 1, Number: 1, Name: "Wiedersehen", AirDate: "2020-01-01"}, {Season: 2, Number: 4, Name: "Wiedersehen", AirDate: "2021-02-02"}}
	got := MatchEpisode("Serie", Recording{Title: "Serie: Wiedersehen", Aired: time.Date(2021, 2, 3, 0, 0, 0, 0, time.Local)}, eps)
	if got.Level != MatchNone || len(got.Candidates) != 2 || got.Candidates[0].Season != 2 {
		t.Errorf("two equal titles: %+v (the nearer air date first)", got)
	}
	if got := MatchEpisode("Serie", Recording{Title: "Serie"}, nil); got.Level != MatchNone {
		t.Errorf("empty list: %+v", got)
	}
}
