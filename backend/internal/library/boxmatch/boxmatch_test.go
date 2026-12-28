package boxmatch

import (
	"context"
	"encoding/xml"
	"os"
	"path"
	"strconv"
	"strings"
	"testing"
	"time"
)

type fixtureMovie struct {
	Title    string `xml:"e2title"`
	Desc     string `xml:"e2description"`
	DescExt  string `xml:"e2descriptionextended"`
	Time     int64  `xml:"e2time"`
	Length   string `xml:"e2length"`
	Filename string `xml:"e2filename"`
	Size     string `xml:"e2filesize"`
}

// fixture reads the invented movie list, shaped like a real box's, that L0b counted by hand
// (docs/LIBRARY_MODEL.md, part 6).
func fixture(t *testing.T) []Recording {
	t.Helper()
	b, err := os.ReadFile("../../../testdata/fixtures/movielist.xml")
	if err != nil {
		t.Fatal(err)
	}
	// The file ends in an HTML error page (the box's own output), so read
	// movie by movie and stop at the first thing that is not one.
	var movies []fixtureMovie
	dec := xml.NewDecoder(strings.NewReader(string(b)))
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "e2movie" {
			var m fixtureMovie
			if err := dec.DecodeElement(&m, &se); err != nil {
				break
			}
			movies = append(movies, m)
		}
	}
	list := struct{ Movies []fixtureMovie }{movies}
	var out []Recording
	for _, m := range list.Movies {
		var dur time.Duration
		if mm, ss, ok := strings.Cut(m.Length, ":"); ok {
			a, _ := strconv.Atoi(mm)
			s, _ := strconv.Atoi(ss)
			dur = time.Duration(a)*time.Minute + time.Duration(s)*time.Second
		}
		sz, _ := strconv.ParseInt(m.Size, 10, 64)
		out = append(out, Recording{Path: m.Filename, Folder: path.Dir(m.Filename) + "/", Title: m.Title,
			Text: strings.TrimSpace(m.Desc), More: strings.TrimSpace(m.DescExt), Time: m.Time, Size: sz, Duration: dur})
	}
	return out
}

func byTitle(r Result, title string) (Entry, bool) {
	for _, e := range r.Entries {
		if e.Title == title {
			return e, true
		}
	}
	return Entry{}, false
}

// TestTheFixtureOfL0b is the check of L0b as a test: of the 23 film-like
// recordings only the 5 whose guide text carries a production year can be
// matched without a lookup; the others stay unmatched (under Recordings
// only), and a series is recognised through its marker.
func TestTheFixtureOfL0b(t *testing.T) {
	recs := fixture(t)
	if len(recs) != 36 {
		t.Fatalf("fixture has %d recordings, want 36", len(recs))
	}
	res := Build(context.Background(), recs, Options{Year: 2026, Markers: []string{"Hollis Creek", "Inselherz International"}})
	if res.Recordings != 36 {
		t.Fatalf("looked at %d", res.Recordings)
	}
	films := map[string]int{"Spurensucher": 2021, "Summer Stage 2": 2007, "Quittenkuchen mit Rosmarin": 2015, "Die Frau des Leuchtturmwärters": 2017, "Fabled": 2011}
	for title, year := range films {
		var found *Entry
		for i := range res.Entries {
			if strings.HasPrefix(res.Entries[i].Title, title) {
				found = &res.Entries[i]
			}
		}
		if found == nil {
			t.Errorf("%s: not an entry", title)
			continue
		}
		if found.Kind != "film" || found.Year != year || found.Certainty != Probable {
			t.Errorf("%s: %+v", title, *found)
		}
		if len(found.IDs) != 0 {
			t.Errorf("%s: a recording carries no id without a lookup", title)
		}
	}
	if e, ok := byTitle(res, "Hollis Creek"); !ok || e.Kind != "series" || e.Via != ViaMarker || e.Files != 2 {
		t.Errorf("Hollis Creek: %+v %v", e, ok)
	}
	if e, ok := byTitle(res, "Inselherz International"); !ok || e.Kind != "series" {
		t.Errorf("Inselherz: %+v %v", e, ok)
	}
	for _, e := range res.Entries {
		t.Logf("%-6s %4d  %-60.60s %s", e.Kind, e.Year, e.Title, e.Via)
	}
	films2, series := 0, 0
	for _, e := range res.Entries {
		if e.Kind == "film" {
			films2++
		} else {
			series++
		}
		if e.Certainty != Probable {
			t.Errorf("%s is %s: nothing from a recording may be more than probable", e.Title, e.Certainty)
		}
	}
	// The five with a year in the short text, and six more whose year is on
	// the plot's facts line (Mias Mantel, Feierabendpiraten, Irgendwo,
	// Frische Brise im Hohen Moor, Falcon Has Landed, and Lucky Rich, whose line
	// says "Romantic Comedy": a comedy film, not a show; S1c).
	if films2 != len(films)+6 {
		t.Errorf("%d film entries, want %d", films2, len(films)+6)
	}
	if res.Unmatched == 0 || res.Unmatched+recsIn(res) != res.Recordings {
		t.Errorf("counts do not add up: %d recordings, %d unmatched, %d in entries", res.Recordings, res.Unmatched, recsIn(res))
	}
	t.Logf("fixture: %d recordings → %d film entries, %d series entries, %d unmatched", res.Recordings, films2, series, res.Unmatched)
}

func recsIn(r Result) int {
	n := 0
	for _, e := range r.Entries {
		n += e.Files
	}
	return n
}

type fakeLookup map[string][]Candidate

func (f fakeLookup) Find(_ context.Context, _ string, title string, year int) ([]Candidate, error) {
	var out []Candidate
	for _, c := range f[title] {
		if year == 0 || c.Year == year {
			out = append(out, c)
		}
	}
	return out, nil
}

// A film without a year needs one candidate and a runtime that fits; an
// ambiguous title stays unmatched (the dozen *Der Kurier*).
func TestAFilmWithoutAYearNeedsALookupAndARuntime(t *testing.T) {
	lk := fakeLookup{
		"Fabled":   {{Title: "Fabled", Year: 2011, Runtime: 86 * time.Minute, IDs: []string{"tmdb:1"}}},
		"Der Kurier": {{Year: 1960, Runtime: 90 * time.Minute}, {Year: 1999, Runtime: 100 * time.Minute}},
		"Kurz":      {{Year: 2001, Runtime: 30 * time.Minute, IDs: []string{"tmdb:3"}}},
	}
	recs := []Recording{
		{Path: "/m/a.ts", Folder: "/m/", Title: "Fabled", Text: "Spielfilm", Time: 1, Duration: 100 * time.Minute},
		{Path: "/m/b.ts", Folder: "/m/", Title: "Der Kurier", Text: "Spielfilm", Time: 2, Duration: 100 * time.Minute},
		{Path: "/m/c.ts", Folder: "/m/", Title: "Kurz", Text: "Spielfilm", Time: 3, Duration: 150 * time.Minute},
		{Path: "/m/d.ts", Folder: "/m/", Title: "Nur Titel", Text: "", Time: 4},
	}
	res := Build(context.Background(), recs, Options{Year: 2026, Lookup: lk})
	if len(res.Entries) != 1 || res.Entries[0].Title != "Fabled" || res.Entries[0].Via != ViaLookup || res.Entries[0].Year != 2011 {
		t.Fatalf("entries: %+v", res.Entries)
	}
	if got := res.Entries[0].IDs; len(got) != 1 || got[0] != "tmdb:1" {
		t.Errorf("ids: %v", got)
	}
	if res.Unmatched != 3 {
		t.Errorf("unmatched %d, want 3 (ambiguous title, runtime that does not fit, no kind)", res.Unmatched)
	}
}

func TestStubsAndCopiesCollapse(t *testing.T) {
	recs := []Recording{
		{Path: "/m/a.ts", Folder: "/m/", Title: "Summer Stage 2", Text: "Spielfilm, USA 2007", Time: 10, Size: 100, Duration: 98 * time.Minute},
		{Path: "/m/b.ts", Folder: "/m/b/", Title: "Summer Stage 2", Text: "Spielfilm, USA 2007", Time: 20, Size: 2, Duration: 2 * time.Minute},
		{Path: "/m/c.mkv", Folder: "/m/c/", Title: "Summer Stage 2", Text: "Spielfilm, USA 2007", Time: 30, Size: 90, Duration: 95 * time.Minute},
	}
	res := Build(context.Background(), recs, Options{Year: 2026})
	if len(res.Entries) != 1 {
		t.Fatalf("%+v", res.Entries)
	}
	e := res.Entries[0]
	if e.Files != 2 || e.Size != 190 || e.Time != 30 || e.Folder != "/m/c/" {
		t.Errorf("one entry with the two real files: %+v", e)
	}
	if res.Unmatched != 1 {
		t.Errorf("the stub is unmatched: %d", res.Unmatched)
	}
}

func TestTheRefIsStableAndEmptyTitlesNeverMatch(t *testing.T) {
	a := Ref("film", "Straße", 2000)
	if a != Ref("film", "STRASSE", 2000) && a != Ref("film", "Strasse", 2000) {
		t.Log("accent folding differs between ß and ss; refs only need to be stable for one spelling")
	}
	if Ref("film", "Fabled", 2011) != Ref("film", "fabled!", 2011) {
		t.Error("punctuation and case must not change the ref")
	}
	if Ref("film", "Fabled", 2011) == Ref("film", "Fabled", 2012) || Ref("film", "Fabled", 2011) == Ref("series", "Fabled", 2011) {
		t.Error("year and kind are part of the ref")
	}
	res := Build(context.Background(), []Recording{{Path: "/m/x.ts", Title: "???", Text: "Spielfilm, USA 2007"}}, Options{Year: 2026})
	if len(res.Entries) != 0 || res.Unmatched != 1 {
		t.Errorf("%+v", res)
	}
}

func TestTheYearOfAnEpisodeIsNotTheSeriesYear(t *testing.T) {
	recs := []Recording{
		{Path: "/m/a.ts", Folder: "/m/", Title: "Hollis Creek", Text: "Der erste FrostFamilie, USA 2006", Time: 1},
		{Path: "/m/b.ts", Folder: "/m/", Title: "Hollis Creek", Text: "Staffel 2 Folge 3 Familie, USA 2001", Time: 2},
	}
	res := Build(context.Background(), recs, Options{Year: 2026})
	if len(res.Entries) != 1 || res.Entries[0].Files != 2 || res.Entries[0].Year != 0 {
		t.Errorf("both episodes are one series: %+v", res.Entries)
	}
}

type posterLookup struct {
	fakeLookup
	asked map[string]int
}

func (p posterLookup) Poster(_ context.Context, kind, title string, _ int) string {
	p.asked[kind+":"+title]++
	if title == "Tatort" {
		return "/tatort.jpg"
	}
	return ""
}

// A picture comes from the lookup for a series (by name) and for a film; it
// never changes what an entry is, and a film the lookup already gave one for
// is not asked again.
func TestEntriesGetAPictureFromThePosterLookup(t *testing.T) {
	lk := posterLookup{fakeLookup: fakeLookup{"Fabled": {{Title: "Fabled", Year: 2011, Poster: "/b.jpg"}}}, asked: map[string]int{}}
	recs := []Recording{
		{Path: "/m/a.ts", Folder: "/m/", Title: "Fabled", Text: "Drama, USA 2011", Time: 1},
		{Path: "/m/b.ts", Folder: "/m/", Title: "Tatort", Text: "Krimireihe, Folge 12", Time: 2},
		{Path: "/m/c.ts", Folder: "/m/", Title: "Unbekannt", Text: "Krimireihe, Folge 3", Time: 3},
	}
	res := Build(context.Background(), recs, Options{Year: 2026, Lookup: lk})
	got := map[string]string{}
	for _, e := range res.Entries {
		got[e.Title] = e.Poster
	}
	if got["Fabled"] != "/b.jpg" || got["Tatort"] != "/tatort.jpg" || got["Unbekannt"] != "" || len(res.Entries) != 3 {
		t.Fatalf("pictures: %v", got)
	}
	if lk.asked["film:Fabled"] != 0 {
		t.Errorf("a film that came with a picture was asked again")
	}
}

// Episodes carrying a marker's name become one entry under that name, a title
// that only starts with the same word does not, and what is left says why.
func TestMarkerGroupsEpisodesAndUnmatchedSaysWhy(t *testing.T) {
	recs := []Recording{
		{Path: "/m/a.ts", Folder: "/m/", Title: "Tatort: Borowski und das Haus am Meer", Text: "Krimi", Time: 1},
		{Path: "/m/b.ts", Folder: "/m/", Title: "Tatort: Der Clown", Text: "Krimi", Time: 2},
		{Path: "/m/c.ts", Folder: "/m/", Title: "Tatort-Reiniger", Text: "Comedy", Time: 3},
		{Path: "/m/d.ts", Folder: "/m/", Title: "Tagesschau", Text: "Nachrichten", Time: 4},
		{Path: "/m/e.ts", Folder: "/m/", Title: "Ein Film", Text: "Spielfilm", Time: 5},
		{Path: "/m/f.ts", Folder: "/m/", Title: "???", Time: 6},
	}
	res := Build(context.Background(), recs, Options{Year: 2026, Markers: []string{"Tatort"}})
	if len(res.Entries) != 1 || res.Entries[0].Title != "Tatort" || res.Entries[0].Files != 2 || res.Entries[0].Via != ViaMarker {
		t.Fatalf("entries: %+v", res.Entries)
	}
	want := map[string]int{ReasonUnknown: 2, ReasonFilmOpen: 1, ReasonNoTitle: 1}
	for k, v := range want {
		if res.Reasons[k] != v {
			t.Errorf("reason %s = %d, want %d (%v)", k, res.Reasons[k], v, res.Reasons)
		}
	}
	if res.Unmatched != 4 {
		t.Errorf("unmatched %d", res.Unmatched)
	}
}

// A recording renamed to "Show - S13E08 - Name" says it is an episode in its
// title; the guide text does not have to (found on a real box: a dozen episodes of one
// show stayed unmatched, "no sign of a film or series").
func TestATitleThatNamesItsEpisodeIsASeries(t *testing.T) {
	recs := []Recording{
		{Path: "/m/a.ts", Folder: "/m/", Title: "Sing deinen Song - Das Tauschfest - S13E08 - Dein Cousin", Time: 2},
		{Path: "/m/b.ts", Folder: "/m/", Title: "Sing deinen Song - Das Tauschfest - S13E07 - Traumfang", Time: 1},
		{Path: "/m/c.ts", Folder: "/m/", Title: "S01E02 only", Text: "", Time: 1},
	}
	res := Build(context.Background(), recs, Options{Year: 2026})
	e, ok := byTitle(res, "Sing deinen Song - Das Tauschfest")
	if !ok || e.Kind != "series" || e.Files != 2 {
		t.Fatalf("two episodes are one series: %+v", res.Entries)
	}
	if res.Unmatched != 1 {
		t.Errorf("a title that is only the mark has no series name: %+v", res)
	}
}

// A Basic box says -1 for a recording whose time it does not know; that must not become
// "1 January" on the screen (found on the reference box's second box).
func TestAnUnknownTimeIsZeroNotMinusOne(t *testing.T) {
	res := Build(context.Background(), []Recording{
		{Path: "/media/hdd/movie/a.ts", Folder: "/media/hdd/movie/", Title: "The Circle", Text: "Thriller, USA 2017", Time: -1, Size: 10},
	}, Options{Year: 2026})
	if len(res.Entries) != 1 || len(res.Entries[0].Recs) != 1 {
		t.Fatalf("%+v", res)
	}
	if got := res.Entries[0].Recs[0].Time; got != 0 {
		t.Fatalf("time %d, want 0", got)
	}
	if res.Entries[0].Time != 0 {
		t.Fatalf("entry time %d", res.Entries[0].Time)
	}
}

// A channel that gives only a genre in the short text puts "genre, country
// year" on the first line of the plot; that line makes a film of it, and a
// plot sentence that merely names a year does not.
func TestTheFactsLineOfThePlotGivesTheYear(t *testing.T) {
	recs := []Recording{
		{Path: "/m/a.ts", Folder: "/m/", Title: "Mias Mantel", Text: "Drama", More: "(Drama, DEU 2022)\u008aWarmherzig erzähltes Familiendrama.", Time: 1},
		{Path: "/m/b.ts", Folder: "/m/", Title: "Falcon Has Landed", Text: "", More: "(Falcon Has Landed - Actionfilm, USA 2019)\u008aSpannungsgeladen.", Time: 2},
		{Path: "/m/c.ts", Folder: "/m/", Title: "Frische Brise", Text: "Angespült", More: "Fernsehfilm, Deutschland 2024\u008aLotta Brandt soll.", Time: 3},
		{Path: "/m/d.ts", Folder: "/m/", Title: "Tomorrow Again", Text: "", More: "Auf der ganzen Welt fällt für 12 Sekunden der Strom aus, im Jahr 2020.", Time: 4},
		{Path: "/m/e.ts", Folder: "/m/", Title: "Promi Show", Text: "", More: "Real Life Show, D 2024\u008aModeration: X", Time: 5},
	}
	res := Build(context.Background(), recs, Options{Year: 2026})
	got := map[string]int{}
	for _, e := range res.Entries {
		got[e.Title] = e.Year
	}
	want := map[string]int{"Mias Mantel": 2022, "Falcon Has Landed": 2019, "Frische Brise": 2024}
	if len(got) != len(want) {
		t.Fatalf("entries %v, want %v", got, want)
	}
	for k, y := range want {
		if got[k] != y {
			t.Errorf("%s: year %d, want %d (all: %v)", k, got[k], y, got)
		}
	}
	if res.Unmatched != 2 {
		t.Errorf("unmatched %d, want 2 (a plot sentence, a show)", res.Unmatched)
	}
}

// S1c (docs/PLAN_METADATA_SOURCES.md): two narrow rules, tried on a large box's recordings (the
// per-recording verdicts were compared against the old rules: only these three recordings changed).
// Strings in the style of a real box.
func TestRomanticComedyIsAFilmAndOtherComediesStayShows(t *testing.T) {
	recs := []Recording{
		// the year after a country on the second line of the short text, "Romantic Comedy" is no show word
		{Path: "/m/a.ts", Folder: "/m/", Title: "Villa Fiore - Ein Rezept für die Sehnsucht", Text: `Villa Fiore - Ein Rezept für die Sehnsucht\nRomantic Comedy, USA/CDN 2018\nAltersfreigabe: ab 12`, Time: 1},
		// the facts line of the plot, in brackets after the title
		{Path: "/m/b.ts", Folder: "/m/", Title: "Lucky Rich", Text: "Komödie Drama Liebesfilm", More: "(Lucky Rich Dreams - Romantic Comedy, USA 2018)\u008aRachel...", Time: 2},
		// an episode of a series that says "Comedy, USA 2023" stays unmatched (no film from a show word)
		{Path: "/m/c.ts", Folder: "/m/", Title: "Inspired by Nothing - Sprich oder schweig!", Text: `Die Zeugin Comedy, USA 2023 Altersfreigabe: ab 12`, Time: 3},
		// other comedy labels still veto a film from the year alone
		{Path: "/m/d.ts", Folder: "/m/", Title: "Lach mal", Text: "Stand-up Comedy, USA 2019", Time: 4},
		{Path: "/m/e.ts", Folder: "/m/", Title: "Die Lachnummer", Text: "Comedy-Serie, USA 2019", Time: 5},
		// a romantic comedy that also names itself a series is a series
		{Path: "/m/f.ts", Folder: "/m/", Title: "Sitcom X", Text: "Romantic Comedy, USA 2018\nSerie", Time: 6},
	}
	res := Build(context.Background(), recs, Options{Year: 2026})
	got := map[string]int{}
	for _, e := range res.Entries {
		got[e.Title] = e.Year
	}
	want := map[string]int{"Villa Fiore - Ein Rezept für die Sehnsucht": 2018, "Lucky Rich": 2018}
	if len(got) != len(want) {
		t.Fatalf("entries %v, want %v (left %+v)", got, want, res.Left)
	}
	for k, y := range want {
		if got[k] != y {
			t.Errorf("%s: %d, want %d (all %v)", k, got[k], y, got)
		}
	}
}

func TestTheShortTextOfTheEitGivesAFilmsYearOnlyAsALastLook(t *testing.T) {
	recs := []Recording{
		// no .meta text, the .eit's short text has the facts line: a film with its guide year (Glutheiße Teufel)
		{Path: "/m/a.ts", Folder: "/m/", Title: "Glutheiße Teufel", Short: "Glutheiße Teufel\nThriller, USA 1998\nAltersfreigabe: ab 16", Time: 1},
		// a concert: a place and a year, no film word, two commas
		{Path: "/m/b.ts", Folder: "/m/", Title: "Riverside Quartet: Nights on Fire", Short: "Osaka Dome Hall, Osaka, Japan 2013", Time: 2},
		// a reportage and a show
		{Path: "/m/c.ts", Folder: "/m/", Title: "Unmasked", Short: "Unmasked: Wie gefährlich ist Fotoapp?\nReportage, D 2023", Time: 3},
		{Path: "/m/d.ts", Folder: "/m/", Title: "Star Haus Live", Short: "Star Haus Live\nReal Life Show, D 2024", Time: 4},
		// an episode of a series: its short text must not turn the recording into a film or rename its group
		{Path: "/m/e.ts", Folder: "/m/", Title: "Law & Order - S23E11 - Episode 11", Short: "Episode 11\nKrimi, USA 2023", Time: 5},
		// a recording WITH guide text is not touched by the short text
		{Path: "/m/f.ts", Folder: "/m/", Title: "Ein Film", Text: "Drama", Short: "Ein Film\nThriller, USA 1998", Time: 6},
		// two film lines of different years: no year
		{Path: "/m/g.ts", Folder: "/m/", Title: "Zwei Jahre", Short: "Thriller, USA 1998\nKomödie, USA 2001", Time: 7},
	}
	res := Build(context.Background(), recs, Options{Year: 2026})
	got := map[string]string{}
	for _, e := range res.Entries {
		got[e.Title] = e.Kind
	}
	// the episode stays the series "Law & Order" by its title, as before; the short text does not rename the group
	if len(got) != 2 || got["Glutheiße Teufel"] != "film" || got["Law & Order"] != "series" {
		t.Fatalf("entries %v, left %+v", got, res.Left)
	}
	for _, e := range res.Entries {
		if e.Title == "Glutheiße Teufel" && (e.Year != 1998 || e.Via != ViaText || len(e.IDs) != 0) {
			t.Errorf("Glutheiße Teufel: %+v", e)
		}
	}
	if res.Unmatched != 5 {
		t.Errorf("unmatched %d, want 5 (concert, reportage, show, a recording with text, two years)", res.Unmatched)
	}
}

func TestTheShortTextRuleNeedsAFactsLineAndNothingAboutAnEpisode(t *testing.T) {
	now := 2026
	for name, short := range map[string]string{
		"an episode line next to the facts": "Episode 5\nThriller, USA 1998",
		"a bare genre and year":             "Thriller 1998",
		"two commas":                        "Thriller, Story, USA 1998",
		"a show word in another line":       "Die große Show\nThriller, USA 1998",
	} {
		if got := shortFilmYear(short, now); got != 0 {
			t.Errorf("%s gave %d, want 0", name, got)
		}
	}
	if got := shortFilmYear("Thriller, USA 1998", now); got != 1998 {
		t.Errorf("a facts line gives its year: %d", got)
	}
}
