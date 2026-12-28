package match

import "testing"

// The matching corpus: fixed expected results. Changing a rule must change a
// row here on purpose (docs/LIBRARY_MODEL.md, part 7).

type pair struct {
	name   string
	a, b   Item
	want   Certainty
	merge  bool
	via    string
	conflt bool
}

func film(title string, year int, ids ...string) Item {
	return Item{Kind: "film", Title: title, Year: year, IDs: ids}
}
func series(title string, year int, ids ...string) Item {
	return Item{Kind: "series", Title: title, Year: year, IDs: ids}
}

var corpus = []pair{
	// Same title, different works.
	{name: "doctor who by id", a: series("Doctor Who", 1963, "tvdb:76107"), b: series("Doctor Who", 2005, "tvdb:78804"), want: None},
	{name: "doctor who same id", a: series("Doctor Who", 2005, "tvdb:78804"), b: series("Doctor Who (2005)", 2005, "tvdb:78804"), want: Sure, merge: true, via: ViaID},
	{name: "doctor who recording right year", a: series("Doctor Who", 1963), b: series("Doctor Who", 1963, "tvdb:76107"), want: Probable, via: ViaTitle},
	{name: "doctor who wrong year", a: series("Doctor Who", 1963), b: series("Doctor Who", 2005, "tvdb:78804"), want: Uncertain, via: ViaTitle},
	{name: "office us uk by id", a: series("The Office", 2005, "tvdb:73244"), b: series("The Office", 2001, "tvdb:78107"), want: None},
	{name: "office without id", a: series("The Office", 0), b: series("The Office", 2005, "tvdb:73244"), want: Uncertain, via: ViaTitle},
	{name: "battlestar", a: series("Battlestar Galactica", 1978), b: series("Battlestar Galactica", 2004), want: Uncertain, via: ViaTitle},
	{name: "dune years", a: film("Dune", 1984), b: film("Dune", 2021), want: Uncertain, via: ViaTitle},
	{name: "dune part two is another film", a: film("Dune", 2021), b: film("Dune: Part Two", 2024), want: None},
	{name: "ghostbusters", a: film("Ghostbusters", 1984), b: film("Ghostbusters", 2016), want: Uncertain, via: ViaTitle},
	{name: "italian job", a: film("The Italian Job", 1969, "tmdb:1"), b: film("The Italian Job", 2003, "tmdb:2"), want: None},
	{name: "hawaii five-0 article-free", a: series("Hawaii Five-0", 1968), b: series("Hawaii Five 0", 1968), want: Probable, via: ViaTitle},
	{name: "das boot kind differs", a: film("Das Boot", 1981, "tmdb:387"), b: series("Das Boot", 2018, "tmdb:387"), want: None},
	// A remake with one title in one year.
	{name: "carrie same year ids differ", a: film("Carrie", 2013, "tmdb:1"), b: film("Carrie", 2013, "tmdb:2"), want: None},
	{name: "carrie same year no ids", a: film("Carrie", 2013), b: film("Carrie", 2013), want: Probable, via: ViaTitle},
	// Series with and without an episode suffix.
	{name: "tatort episode", a: series("Tatort: Borowski und der stille Gast", 0), b: series("Tatort", 1970), want: Uncertain, via: ViaSeries},
	{name: "tatort episode with year", a: series("Tatort: Borowski", 1970), b: series("Tatort", 1970), want: Probable, via: ViaSeries},
	{name: "tatort reiniger", a: series("Tatort-Reiniger", 1970), b: series("Tatort", 1970), want: None},
	{name: "bones alias half", a: series("Bones - Die Knochenjägerin", 2005), b: series("Bones", 2005), want: Probable, via: ViaSeries},
	// Aliases.
	{name: "alias film half", a: film("My Winter Roots - Mein Winter-Stammbaum", 2020), b: film("My Winter Roots", 2020), want: Probable, via: ViaAlias},
	{name: "alias film half no year", a: film("Last Orbit - Aufbruch zum Mars", 0), b: film("Last Orbit", 2018), want: Uncertain, via: ViaAlias},
	{name: "alias never for another film", a: film("Winter Pie - Mit Liebe gerührt", 2020), b: series("Winter Pie", 2020), want: None},
	{name: "alias half is not sure", a: film("Last Orbit - Aufbruch zum Mars", 2018), b: film("Last Orbit", 2018, "tmdb:369972"), want: Probable, via: ViaAlias},
	// Daily and recurring shows.
	{name: "soap", a: series("Hafenallee, Westkai", 1992), b: series("Hafenallee Westkai", 1992), want: Probable, via: ViaTitle},
	// Punctuation and symbols.
	{name: "rec", a: film("[REC]", 2007), b: film("REC", 2007), want: Probable, via: ViaTitle},
	{name: "rec sequel differs", a: film("[REC]²", 2009), b: film("[REC]", 2007), want: None},
	{name: "rec sequel same", a: film("[REC]²", 2009), b: film("[REC] 2", 2009), want: Probable, via: ViaTitle},
	{name: "mash", a: series("M*A*S*H", 1972), b: series("MASH", 1972), want: Probable, via: ViaTitle},
	{name: "mr robot", a: series("Mr. Robot", 2015), b: series("Mr Robot", 2015), want: Probable, via: ViaTitle},
	{name: "law and order", a: series("Law & Order: SVU", 1999), b: series("Law and Order: SVU", 1999), want: Probable, via: ViaTitle},
	{name: "und", a: film("Stolz und Vorurteil", 2005), b: film("Stolz & Vorurteil", 2005), want: Probable, via: ViaTitle},
	{name: "equals sign", a: film("=", 2020), b: film("=", 2020), want: None},
	{name: "empty bangs", a: film("!!!", 0), b: film("???", 0), want: None},
	{name: "equals sign by id", a: film("=", 2020, "tmdb:9"), b: film("=", 2020, "tmdb:9"), want: Sure, merge: true, via: ViaID},
	{name: "se7en", a: film("Se7en", 1995), b: film("Seven", 1995), want: None},
	{name: "tar", a: film("Tár", 2022), b: film("Tar", 2022), want: Probable, via: ViaTitle},
	{name: "up is not stripped", a: film("Up", 2009), b: film("Up", 2009), want: Probable, via: ViaTitle},
	{name: "number title is not a year", a: film("21", 2008), b: film("21", 2008), want: Probable, via: ViaTitle},
	{name: "1917", a: film("1917", 2019), b: film("1917", 2019), want: Probable, via: ViaTitle},
	{name: "2001", a: film("2001: A Space Odyssey", 1968), b: film("2001 - A Space Odyssey", 1968), want: Probable, via: ViaTitle},
	{name: "tron two films", a: film("Tron: Legacy", 2010), b: film("TRON", 1982), want: None},
	// Spelling.
	{name: "strasse", a: film("Die Straße", 1999), b: film("Die Strasse", 1999), want: Probable, via: ViaTitle},
	{name: "maedchen", a: film("Mädchen", 1999), b: film("Maedchen", 1999), want: Probable, via: ViaTitle},
	{name: "cafe", a: film("Café", 1999), b: film("Cafe", 1999), want: Probable, via: ViaTitle},
	{name: "oeuvre", a: film("Œuvre", 1999), b: film("Oeuvre", 1999), want: Probable, via: ViaTitle},
	{name: "dashes", a: film("Ocean’s Eleven – Das Original", 1960), b: film("Ocean's Eleven - Das Original", 1960), want: Probable, via: ViaTitle},
	{name: "ellipsis", a: film("Wait…", 2000), b: film("Wait...", 2000), want: Probable, via: ViaTitle},
	{name: "roman", a: film("Rocky II", 1979), b: film("Rocky 2", 1979), want: Probable, via: ViaTitle},
	{name: "leading article", a: film("The Matrix", 1999), b: film("Matrix", 1999), want: Probable, via: ViaTitle},
	{name: "trailing article", a: film("Matrix, The", 1999), b: film("The Matrix", 1999), want: Probable, via: ViaTitle},
	{name: "der", a: film("Der Pate", 1972), b: film("Pate", 1972), want: Probable, via: ViaTitle},
	// File-name fallback: the lost "?" does not matter.
	{name: "file name fallback", a: film("Unmasked: Wie gefährlich ist Fotoapp", 2023), b: film("Unmasked: Wie gefährlich ist Fotoapp?", 2023), want: Probable, via: ViaTitle},
	// Id conflicts.
	{name: "imdb same, tmdb differs", a: film("X", 2000, "imdb:tt1", "tmdb:1"), b: film("X", 2000, "imdb:tt1", "tmdb:2"), want: None, conflt: true, via: ViaID},
	{name: "tmdb same number film and series", a: film("X", 2000, "tmdb:5"), b: series("X", 2000, "tmdb:5"), want: None},
	{name: "legacy plex guid is no id", a: film("Heat", 1995, "plex:movie/5d77"), b: film("Heat", 1995, "plex:movie/5d77"), want: Sure, merge: true, via: ViaID},
	{name: "disjoint namespaces compare titles", a: film("Heat", 1995, "imdb:tt0113277"), b: film("Heat", 1995, "tmdb:949"), want: Probable, via: ViaTitle},
	// Manual correction.
	{name: "manual link", a: Item{Kind: "film", Title: "Der Kurier", Manual: "g1"}, b: Item{Kind: "film", Title: "The Spy", Manual: "g1"}, want: Manual, merge: true, via: ViaManual},
	{name: "manual link beats an id conflict", a: Item{Kind: "film", Title: "A", IDs: []string{"tmdb:1"}, Manual: "g"}, b: Item{Kind: "film", Title: "B", IDs: []string{"tmdb:2"}, Manual: "g"}, want: Manual, merge: true, via: ViaManual},
}

func TestCorpus(t *testing.T) {
	for _, c := range corpus {
		t.Run(c.name, func(t *testing.T) {
			for _, ab := range [][2]Item{{c.a, c.b}, {c.b, c.a}} {
				r := Compare(ab[0], ab[1])
				if r.Certainty != c.want || r.Merge != c.merge || r.Via != c.via || r.Conflict != c.conflt {
					t.Errorf("Compare(%q, %q) = %+v, want certainty %s merge %v via %q conflict %v", ab[0].Title, ab[1].Title, r, c.want, c.merge, c.via, c.conflt)
				}
			}
		})
	}
}

// Only sure and manual may merge: whatever the corpus holds.
func TestOnlySureAndManualMerge(t *testing.T) {
	for _, c := range corpus {
		r := Compare(c.a, c.b)
		if r.Merge != r.Certainty.MayMerge() || (r.Conflict && r.Merge) {
			t.Errorf("%s: merge %v for %s (conflict %v)", c.name, r.Merge, r.Certainty, r.Conflict)
		}
	}
}

func TestBestDowngradesAmbiguousProbable(t *testing.T) {
	target := film("Carrie", 2013)
	one := []Item{film("Carrie", 2013, "tmdb:1"), film("Carrie", 1976, "tmdb:3")}
	if i, r := Best(target, one); i != 0 || r.Certainty != Probable {
		t.Errorf("one candidate: %d %+v", i, r)
	}
	two := []Item{film("Carrie", 2013, "tmdb:1"), film("Carrie", 2013, "tmdb:2")}
	if _, r := Best(target, two); r.Certainty != Uncertain || r.Merge {
		t.Errorf("two candidates must stay uncertain, got %+v", r)
	}
	if i, _ := Best(target, nil); i != -1 {
		t.Errorf("no candidates gave %d", i)
	}
}

func TestGroup(t *testing.T) {
	items := []Item{
		film("A", 2000, "imdb:tt1"),
		film("A", 2000, "imdb:tt1", "tmdb:1"),
		film("A", 2000, "tmdb:1"),
		film("A", 2000, "tmdb:2", "imdb:tt1"), // glued to the first by imdb, conflicts on tmdb
		film("B", 2000),
	}
	got := Group(items)
	if len(got) != 3 || len(got[0]) != 3 || len(got[1]) != 1 || got[1][0] != 3 {
		t.Errorf("groups = %v", got)
	}
}

func TestKey(t *testing.T) {
	for _, c := range []struct {
		kind string
		ids  []string
		want string
	}{
		{"film", []string{"imdb:tt1", "tmdb:603"}, "film:tmdb:603"},
		{"film", []string{"imdb:tt1"}, "film:imdb:tt1"},
		{"film", []string{"tvdb:5"}, "local:s:r"},
		{"series", []string{"tmdb:1", "tvdb:2"}, "series:tvdb:2"},
		{"series", []string{"tmdb:1"}, "series:tmdb:1"},
		{"series", nil, "local:s:r"},
		{"film", []string{"tmdb:"}, "local:s:r"},
	} {
		if got := Key(c.kind, "s", "r", c.ids); got != c.want {
			t.Errorf("Key(%s,%v) = %q, want %q", c.kind, c.ids, got, c.want)
		}
	}
}

func TestGuessYear(t *testing.T) {
	for _, c := range []struct {
		text string
		year int
		span bool
	}{
		{"Deutschland 2021", 2021, false},
		{"Teenagerkomödie, USA 2007", 2007, false},
		{"Spielfilm Frankreich 2015 (Le goût du matin)", 2015, false},
		{"Familie, USA 2006. Mehr. (WH vom Dienstag, 17.12.2024, 13:45 Uhr)", 2006, false},
		{"Ein Agent im Jahr 1984 gegen das System", 0, false},
		{"Serie, USA 2021-2025", 2021, true},
		{"Serie, D 1992-", 1992, true},
		{"Komödie, USA 2007 und Drama, USA 2008", 0, false},
		{"Sendung am 2024-12-17 wiederholt", 0, false},
		{"Krimi, USA 2999", 0, false},
		{"", 0, false},
	} {
		y, s := GuessYear(c.text, 2026)
		if y != c.year || s != c.span {
			t.Errorf("GuessYear(%q) = %d,%v want %d,%v", c.text, y, s, c.year, c.span)
		}
	}
}

func TestGuessKind(t *testing.T) {
	for _, c := range []struct {
		text   string
		marker bool
		want   string
	}{
		{"Spielfilm, Deutschland 2021", false, "film"},
		{"Teenagerkomödie, USA 2007", false, "film"},
		{"Folge 7: Der Anfang", false, "series"},
		{"Die letzte KlappeFamilie, USA 2006", false, "series"},
		{"Serie, USA 2021-2025", false, "series"},
		{"Ein Abend", true, "series"},
		{"Ein Abend im Fernsehen", false, ""},
		{"", false, ""},
	} {
		if got := GuessKind(c.text, c.marker); got != c.want {
			t.Errorf("GuessKind(%q,%v) = %q want %q", c.text, c.marker, got, c.want)
		}
	}
}
