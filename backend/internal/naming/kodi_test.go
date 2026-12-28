package naming

import (
	"encoding/xml"
	"strings"
	"testing"
)

const nfoHeader = `<?xml version="1.0" encoding="UTF-8" standalone="yes" ?>` + "\n"

func TestMovieNFO(t *testing.T) {
	tests := []struct {
		name string
		in   KodiInfo
		want string
	}{
		{"everything", KodiInfo{
			Title: "Matrix", OriginalTitle: "The Matrix", Year: 1999, Premiered: "1999-03-31", Plot: "Neo wacht auf.",
			Genres: []string{"Action", " Science Fiction "}, Rating: 8.21, Votes: 25000, TMDB: 603, TVDB: 9, IMDb: "tt0133093",
		}, `<movie>
  <title>Matrix</title>
  <originaltitle>The Matrix</originaltitle>
  <year>1999</year>
  <premiered>1999-03-31</premiered>
  <plot>Neo wacht auf.</plot>
  <genre>Action</genre>
  <genre>Science Fiction</genre>
  <ratings>
    <rating name="themoviedb" max="10" default="true">
      <value>8.2</value>
      <votes>25000</votes>
    </rating>
  </ratings>
  <uniqueid type="tmdb" default="true">603</uniqueid>
  <uniqueid type="imdb">tt0133093</uniqueid>
</movie>
`},
		{"title only; same original title, bad date, bad imdb left out", KodiInfo{
			Title: "Heat", OriginalTitle: "Heat", Premiered: "1995", IMDb: "nm123", Rating: 11,
		}, `<movie>
  <title>Heat</title>
</movie>
`},
		{"escaped and cleaned", KodiInfo{Title: "Tom & Jerry <\x01>", Plot: "Zeile 1\r\n  Zeile\t2  "}, `<movie>
  <title>Tom &amp; Jerry &lt;&gt;</title>
  <plot>Zeile 1&#xA;Zeile 2</plot>
</movie>
`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := string(MovieNFO(tt.in))
			if got != nfoHeader+tt.want {
				t.Errorf("MovieNFO =\n%s\nwant\n%s", got, nfoHeader+tt.want)
			}
			if err := xml.Unmarshal([]byte(got), new(struct{})); err != nil {
				t.Errorf("not well-formed: %v", err)
			}
		})
	}
}

func TestShowNFO(t *testing.T) {
	got := string(ShowNFO(KodiInfo{Title: "The Rookie", Year: 2018, TMDB: 79744, TVDB: 350665, IMDb: "tt7587890"}))
	want := nfoHeader + `<tvshow>
  <title>The Rookie</title>
  <year>2018</year>
  <uniqueid type="tmdb" default="true">79744</uniqueid>
  <uniqueid type="tvdb">350665</uniqueid>
  <uniqueid type="imdb">tt7587890</uniqueid>
</tvshow>
`
	if got != want {
		t.Errorf("ShowNFO =\n%s\nwant\n%s", got, want)
	}
}

func TestEpisodeNFO(t *testing.T) {
	tests := []struct {
		name string
		in   KodiEpisode
		want string
	}{
		{"full", KodiEpisode{Title: "Pilot", ShowTitle: "The Rookie", Season: 1, Episode: 1, Plot: "Erster Tag.", Aired: "2018-10-16", TMDB: 1585402},
			`<episodedetails>
  <title>Pilot</title>
  <showtitle>The Rookie</showtitle>
  <season>1</season>
  <episode>1</episode>
  <aired>2018-10-16</aired>
  <plot>Erster Tag.</plot>
  <uniqueid type="tmdb" default="true">1585402</uniqueid>
</episodedetails>
`},
		{"a special keeps season 0", KodiEpisode{Title: "Hinter den Kulissen", ShowTitle: "Bones", Season: 0, Episode: 3},
			`<episodedetails>
  <title>Hinter den Kulissen</title>
  <showtitle>Bones</showtitle>
  <season>0</season>
  <episode>3</episode>
</episodedetails>
`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(EpisodeNFO(tt.in)); got != nfoHeader+tt.want {
				t.Errorf("EpisodeNFO =\n%s\nwant\n%s", got, nfoHeader+tt.want)
			}
		})
	}
}

func TestKodiShowFolder(t *testing.T) {
	tests := []struct{ dir, want string }{
		{"/media/hdd/movie/The Rookie (2018)/Season 01", "/media/hdd/movie/The Rookie (2018)"},
		{"/media/hdd/movie/Bones/Staffel 3/", "/media/hdd/movie/Bones"},
		{"/media/hdd/movie/Bones/stagione 12", "/media/hdd/movie/Bones"},
		{"/media/hdd/movie/Bones/S03", "/media/hdd/movie/Bones"},
		{"/media/hdd/movie/Bones/Specials", "/media/hdd/movie/Bones"},
		{"/media/hdd/movie/Bones", "/media/hdd/movie/Bones"},
		{"/media/hdd/movie/Seasoned", "/media/hdd/movie/Seasoned"},
		{"/media/hdd/movie/Season 1 Highlights", "/media/hdd/movie/Season 1 Highlights"},
	}
	for _, tt := range tests {
		if got := KodiShowFolder(tt.dir); got != tt.want {
			t.Errorf("KodiShowFolder(%q) = %q, want %q", tt.dir, got, tt.want)
		}
	}
}

func TestKodiNames(t *testing.T) {
	tests := []struct{ got, want string }{
		{KodiSeasonPoster(1, ".jpg"), "season01-poster.jpg"},
		{KodiSeasonPoster(12, ".png"), "season12-poster.png"},
		{KodiSeasonPoster(0, ".jpg"), "season-specials-poster.jpg"},
		{KodiMoviePoster("Heat (1995)", ".jpg"), "Heat (1995)-poster.jpg"},
		{KodiMovieFanart("Heat (1995)", ".png"), "Heat (1995)-fanart.png"},
		{KodiMovieLogo("Heat (1995)"), "Heat (1995)-clearlogo.png"},
		{KodiShowPoster(".jpg"), "poster.jpg"},
		{KodiShowFanart(".jpg"), "fanart.jpg"},
		{ImageExt("/abc.PNG"), ".png"},
		{ImageExt("/abc.jpg"), ".jpg"},
		{ImageExt("/abc"), ".jpg"},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("got %q, want %q", tt.got, tt.want)
		}
	}
}

func TestIDTags(t *testing.T) {
	tests := []struct {
		names      []string
		tmdb, tvdb int64
	}{
		{[]string{"Breaking Bad (2008) {tmdb-1396}"}, 1396, 0},
		{[]string{"Show - s01e01 - Pilot", "Show (2000) {tvdb-71663}"}, 0, 71663},
		{[]string{"{tvdb-1} {tmdb-2}", "{tmdb-3}"}, 2, 1},
		{[]string{"Heat (1995)", "{imdb-tt1}"}, 0, 0},
	}
	for _, tt := range tests {
		tm, tv := IDTags(tt.names...)
		if tm != tt.tmdb || tv != tt.tvdb {
			t.Errorf("IDTags(%q) = %d, %d, want %d, %d", tt.names, tm, tv, tt.tmdb, tt.tvdb)
		}
	}
}

func TestFromFileName(t *testing.T) {
	tests := []struct {
		base string
		want Fields
	}{
		{"The Rookie - s01e07 - Die Prüfung", Fields{Title: "The Rookie", Season: 1, Episode: 7, EpisodeTitle: "Die Prüfung"}},
		{"Bones - S00E03", Fields{Title: "Bones", Season: 0, Episode: 3}},
		{"Heat (1995)", Fields{Title: "Heat", Year: 1995}},
		{"Heat (1995) {tmdb-949}", Fields{Title: "Heat", Year: 1995}},
		{"Tagesschau", Fields{Title: "Tagesschau"}},
	}
	for _, tt := range tests {
		if got := FromFileName(tt.base); got != tt.want {
			t.Errorf("FromFileName(%q) = %+v, want %+v", tt.base, got, tt.want)
		}
	}
	if !strings.HasPrefix(nfoHeader, "<?xml") {
		t.Fatal("header")
	}
}
