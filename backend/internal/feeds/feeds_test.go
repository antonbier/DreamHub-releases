package feeds

import (
	"bytes"
	"compress/gzip"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	p := filepath.Join("testdata", name)
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(p, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from the golden file (UPDATE_GOLDEN=1 rewrites):\n%s", name, got)
	}
}

func fixture() []Entry {
	das := Channel{ID: SafeID("main:1:0:19:132F:3EF:1:C00000:0:0:0:"), Name: "Das Erste HD", Logo: "http://192.168.1.10:8765/feeds/abc/picon/das-erste.png", Number: 1, URL: "http://192.168.1.55:8001/1:0:19:132F:3EF:1:C00000:0:0:0:"}
	zdf := Channel{ID: SafeID("main:1:0:19:2B66:3F3:1:C00000:0:0:0:"), Name: `ZDF "HD" & Müller`, Number: 2, URL: "http://192.168.1.55:8001/1:0:19:2B66:3F3:1:C00000:0:0:0:"}
	return []Entry{
		{Channel: das, Group: "Favoriten"},
		{Channel: zdf, Group: "Favoriten"},
		{Channel: das, Group: "Vollständig <alle>"},
		// an internet entry has no stream address on port 8001: nothing to play
		{Channel: Channel{ID: "iptv", Name: "Internet", URL: ""}, Group: "Favoriten"},
		{Channel: Channel{ID: "nl", Name: "Zeile\neins", URL: "http://x/y\n#EXTINF:evil"}, Group: "Neu"},
		// a radio station is marked so a player lists it apart (X4)
		{Channel: Channel{ID: SafeID("main:1:0:2:6F94:44D:1:C00000:0:0:0:"), Name: "Deutschlandfunk", Number: 3, URL: "http://192.168.1.55:8001/1:0:2:6F94:44D:1:C00000:0:0:0:", Radio: true}, Group: "Favourites (Radio)"},
	}
}

func TestPlaylistGolden(t *testing.T) {
	golden(t, "playlist.m3u", Playlist(fixture(), PlaylistOptions{GuideURL: "http://192.168.1.10:8765/feeds/abc/epg.xml"}))
}

func TestPlaylistNeverBreaksALine(t *testing.T) {
	out := string(Playlist(fixture(), PlaylistOptions{}))
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.HasPrefix(l, "#") && !strings.HasPrefix(l, "#EXTM3U") && !strings.HasPrefix(l, "#EXTINF:-1 ") {
			t.Errorf("a line was injected: %q", l)
		}
	}
}

func TestSafeID(t *testing.T) {
	if got := SafeID("1:0:19:132F:3EF:1:C00000:0:0:0:"); got != "1_0_19_132F_3EF_1_C00000_0_0_0_" {
		t.Errorf("got %s", got)
	}
	if SafeID("a:b") == SafeID("a b") || SafeID("a_b") == SafeID("a b") {
		t.Error("distinct inputs must stay distinct")
	}
	if got := SafeID(`x"<&>y`); strings.ContainsAny(got, `"<&> `) {
		t.Errorf("unsafe: %s", got)
	}
}

func progs() []Programme {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	// The night the clocks go back (2026-10-25): 02:00 happens twice, so a
	// programme that starts at 01:30 CEST and one at 02:30 CET are an hour
	// apart in UTC, not three.
	t0 := time.Date(2026, 10, 25, 1, 30, 0, 0, berlin)
	t1 := t0.Add(time.Hour)     // 02:30 CEST
	t2 := t0.Add(2 * time.Hour) // 02:30 CET
	t3 := t0.Add(4 * time.Hour) // leaves a gap after t2's programme
	return []Programme{
		{Channel: SafeID("main:1:0:19:2B66:3F3:1:C00000:0:0:0:"), Start: t0, Stop: t1, Title: "Nachtmagazin", Lang: "de"},
		{Channel: SafeID("main:1:0:19:132F:3EF:1:C00000:0:0:0:"), Start: t2, Stop: t2.Add(time.Hour), Title: `Tagesschau & "mehr"`, Desc: "Nachrichten aus Köln <live>", Category: "News", Lang: "de"},
		{Channel: SafeID("main:1:0:19:132F:3EF:1:C00000:0:0:0:"), Start: t0, Stop: t1, Title: "Wetter", Lang: "de"},
		{Channel: SafeID("main:1:0:19:132F:3EF:1:C00000:0:0:0:"), Start: t3, Stop: t3.Add(30 * time.Minute), Title: "Nach der Lücke"},
		{Channel: "unlisted", Start: t0, Stop: t1, Title: "Nobody"},
		{Channel: SafeID("main:1:0:19:132F:3EF:1:C00000:0:0:0:"), Start: t0, Stop: t0, Title: "Zero length"},
		{Channel: SafeID("main:1:0:19:132F:3EF:1:C00000:0:0:0:"), Start: t0, Stop: t1, Title: ""},
	}
}

func TestGuideGolden(t *testing.T) {
	golden(t, "epg.xml", Guide(fixture(), progs(), "DreamHub"))
}

func TestGuideIsWellFormedAndUTC(t *testing.T) {
	out := Guide(fixture(), progs(), "DreamHub")
	d := xml.NewDecoder(bytes.NewReader(out))
	channels := map[string]int{}
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("not well-formed: %v\n%s", err, out)
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "channel" {
			channels[se.Attr[0].Value]++
		}
	}
	if channels[SafeID("main:1:0:19:132F:3EF:1:C00000:0:0:0:")] != 1 {
		t.Errorf("a channel in two bouquets must appear once: %v", channels)
	}
	s := string(out)
	if strings.Contains(s, "+0200") || strings.Contains(s, "+0100") || !strings.Contains(s, " +0000") {
		t.Errorf("times must be UTC:\n%s", s)
	}
	// 01:30 CEST = 23:30 UTC on the 24th; 02:30 CET = 01:30 UTC.
	for _, want := range []string{`start="20261024233000 +0000"`, `start="20261025013000 +0000"`} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestGzipIsSteadyAndRoundTrips(t *testing.T) {
	raw := Guide(fixture(), progs(), "DreamHub")
	a, b := Gzip(raw), Gzip(raw)
	if !bytes.Equal(a, b) {
		t.Error("same input, different bytes")
	}
	r, err := gzip.NewReader(bytes.NewReader(a))
	if err != nil {
		t.Fatal(err)
	}
	back, _ := io.ReadAll(r)
	if !bytes.Equal(back, raw) {
		t.Error("round trip differs")
	}
}

func TestParseEpisode(t *testing.T) {
	for _, c := range []struct {
		in   string
		s, e int
		ok   bool
	}{
		{"Tatort S01E02", 1, 2, true},
		{"Bones (S 3 E 12)", 0, 0, false},
		{"Bones s3e12 - Der Knochen", 3, 12, true},
		{"Staffel 2, Folge 5: Titel", 2, 5, true},
		{"Season 4 Episode 10", 4, 10, true},
		{"1. Staffel, Folge 7", 1, 7, true},
		{"Folge 2", 0, 0, false},
		{"Ocean's 8", 0, 0, false},
		{"S00E01", 0, 0, false},
		{"S00E8650 - Gefährliche Anziehung", 1, 8650, true},
	} {
		s, e, ok := ParseEpisode(c.in)
		if s != c.s || e != c.e || ok != c.ok {
			t.Errorf("%q: %d %d %v, want %d %d %v", c.in, s, e, ok, c.s, c.e, c.ok)
		}
	}
	if s, e, ok := ParseEpisode("Serie", "Staffel 1, Folge 3 - Es geht los"); !ok || s != 1 || e != 3 {
		t.Errorf("description: %d %d %v", s, e, ok)
	}
}

func TestStripEpisode(t *testing.T) {
	for in, want := range map[string]string{
		"Tatort - S01E02":                     "Tatort",
		"S01E02 Tatort":                       "Tatort",
		"Bones s3e12 - Der Knochen":           "Bones",
		"Die Bergretter (Staffel 2, Folge 5)": "Die Bergretter",
		"Tatort":                              "Tatort",
		"S01E02":                              "S01E02",
		"  Ocean's 8 ":                        "Ocean's 8",
	} {
		if got := StripEpisode(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestGuide_Enrichment(t *testing.T) {
	entries := []Entry{{Channel: Channel{ID: "a", Name: "A", URL: "http://x/1"}}}
	st := time.Date(2026, 11, 8, 20, 15, 0, 0, time.UTC)
	out := string(Guide(entries, []Programme{{
		Channel: "a", Start: st, Stop: st.Add(time.Hour), Title: "Serie",
		Category: "Drama", MoreCategories: []string{"Krimi", "Drama", ""},
		Icon: "http://h/feeds/k/art/p.jpg?a=1&b=2", Season: 2, Episode: 5,
	}, {Channel: "a", Start: st.Add(time.Hour), Stop: st.Add(2 * time.Hour), Title: "Plain"}}, "t"))
	for _, want := range []string{
		"<category>Drama</category>\n    <category>Krimi</category>",
		`<icon src="http://h/feeds/k/art/p.jpg?a=1&amp;b=2"/>`,
		`<episode-num system="xmltv_ns">1.4.</episode-num>`,
		`<episode-num system="onscreen">S02E05</episode-num>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Count(out, "<category>Drama") != 1 || strings.Count(out, "episode-num") != 4 || strings.Count(out, "<icon") != 1 {
		t.Errorf("unexpected counts:\n%s", out)
	}
}

func TestCleanRecTitle(t *testing.T) {
	for in, want := range map[string]string{
		"20220712 2011 - RTLup - Law & Order_ Special Victims": "Law & Order: Special Victims",
		"20220712 2011 - RTLup - Law & Order":                  "Law & Order",
		"Law & Order":                                          "Law & Order",
		"2001 - A Space Odyssey":                               "2001 - A Space Odyssey",
	} {
		if got := CleanRecTitle(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
