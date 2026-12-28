package mock

import (
	"bytes"
	"compress/gzip"
	"encoding/xml"
	"fmt"
	"math/rand"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// A large, made-up IPTV catalogue for trying the channel screens at the size
// real provider lists have (DREAMHUB_MOCK_BIGDATA=1, cmd/dreamhub): two
// playlists of Netcast sources (about 1500 and 400 channels in 60 and 12
// groups, with umlauts, an ampersand, names that two sources share, an adult
// group) and a week of programmes for part of them. Everything is invented —
// no real provider, address or programme. It is deterministic: the same
// channels every run, so a screenshot can be compared with an earlier one.

// BigChannel is one made-up channel of the catalogue.
type BigChannel struct {
	ID    string // tvg-id; empty for a channel the list gives no guide id
	Name  string
	Group string
	Cat   string // the category the programme titles are drawn from
	Chno  int    // tvg-chno, the channel number the list gives; 0 for none
	Radio bool   // a radio station (tvg-type="radio")
	URL   string // the stream address, when it is not a made-up one on the list's host
}

var (
	bigCountries = []string{"DE", "AT", "CH", "IT", "FR", "UK"}
	bigWeights   = []int{400, 150, 120, 300, 300, 230} // sums to 1500
	bigCats      = []string{"News", "Sport", "Kids", "Movies", "Music", "Documentary", "Entertainment", "Regional", "Shopping", "Religion"}

	bigPrefix = []string{"Café", "Münchner", "Zürcher", "Küsten", "Alpen", "Nord", "Rhein", "Donau", "Adria", "Seine", "Themse", "Mond", "Stern",
		"Sonnen", "Wald", "Berg", "Insel", "Blau", "Rot", "Gold", "Silber", "Rock & Roll", "Kaiser", "Lagune", "Tal", "Hafen", "Morgen", "Abend"}
	bigSuffix = map[string][]string{
		"News":          {"Nachrichten", "News", "Aktuell", "Journal"},
		"Sport":         {"Sport", "Arena", "Liga", "Motor"},
		"Kids":          {"Kids", "Kinderwelt", "Toons", "Junior"},
		"Movies":        {"Kino", "Cinema", "Film", "Premiere"},
		"Music":         {"Musik", "Hits", "Beats", "Konzert"},
		"Documentary":   {"Doku", "Welt", "Natur", "Geschichte"},
		"Entertainment": {"Show", "Unterhaltung", "Plus", "Prime"},
		"Regional":      {"Regional", "Lokal", "Land", "Heimat"},
		"Shopping":      {"Shop", "Markt", "Deals", "Angebote"},
		"Religion":      {"Besinnung", "Glaube", "Andacht", "Stille"},
	}
	bigTitles = map[string][]string{
		"News":          {"Nachrichten um acht", "Das Wetter", "Journal am Abend", "Brennpunkt", "Morgenmagazin", "Börse aktuell"},
		"Sport":         {"Sportstudio", "Liga live", "Motorsport Spezial", "Die Highlights", "Wintersport", "Rückblick"},
		"Kids":          {"Kinderstunde", "Abenteuer im Wald", "Die kleine Wolke", "Zeichentrick-Zeit", "Rätselspaß"},
		"Movies":        {"Der Kommissar", "Sommernachtsliebe", "Die letzte Fahrt", "Western-Klassiker", "Komödie der Woche"},
		"Music":         {"Hits der Woche", "Konzert am Abend", "Volksmusik Open Air", "Rock & Pop Archiv", "Die Hitparade"},
		"Documentary":   {"Wildes Europa", "Geschichte der Alpen", "Planet Meer", "Technik von morgen", "Reisen mit Zeit"},
		"Entertainment": {"Die große Show", "Quiz-Duell", "Talk im Turm", "Familienrat", "Kochduell"},
		"Regional":      {"Landesschau", "Heimatjournal", "Aus der Region", "Stadtgespräch", "Markt und Mensch"},
		"Shopping":      {"Angebot des Tages", "Küche und Haushalt", "Schmuck-Special", "Gartenwelt"},
		"Religion":      {"Wort zum Tag", "Gottesdienst", "Stille Stunde", "Orgelmusik"},
	}
)

// bigName makes a name from a prefix and a category word; a name already used
// in the list gets a number, so every name in one list is its own.
func bigName(r *rand.Rand, cat string, used map[string]bool) string {
	suf := bigSuffix[cat]
	base := bigPrefix[r.Intn(len(bigPrefix))] + " " + suf[r.Intn(len(suf))]
	n := base
	for i := 2; used[n]; i++ {
		n = fmt.Sprintf("%s %d", base, i)
	}
	used[n] = true
	return n
}

// BigCatalogue returns the channels of the two playlists, "big" and "mix".
func BigCatalogue() (big, mix []BigChannel) {
	r := rand.New(rand.NewSource(42))
	a1, a2, _ := anchors()
	used := map[string]bool{}
	for _, c := range a1 { // the shared channels keep their names; no other channel takes one
		used[c.Name] = true
	}
	for ci, cc := range bigCountries {
		for i := 0; i < bigWeights[ci]; i++ {
			cat := bigCats[r.Intn(len(bigCats))]
			ch := BigChannel{Name: bigName(r, cat, used), Group: cc + " | " + cat, Cat: cat}
			if r.Intn(10) < 7 { // about 70 % carry a guide id
				ch.ID = fmt.Sprintf("big.%04d", len(big))
			}
			big = append(big, ch)
		}
	}
	// An adult group, which the page is meant to keep out of sight.
	for i := 0; i < 24; i++ {
		big = append(big, BigChannel{Name: fmt.Sprintf("After Dark %02d", i+1), Group: "XXX | After Dark", Cat: "Entertainment"})
	}
	// The second list: 80 names the first one has too (one of them with " HD"),
	// the rest its own, in twelve groups with another spelling.
	mixGroups := []string{"Deutschland", "Österreich", "Schweiz", "Italia", "Sport", "Kinder", "Filme", "Musik", "Dokus", "Nachrichten", "Regional", "Sonstiges"}
	mused := map[string]bool{}
	for _, c := range a2 {
		mused[c.Name] = true
	}
	for i := 0; i < 80; i++ {
		src := big[r.Intn(1500)]
		n := src.Name
		if i%5 == 0 {
			n += " HD"
		}
		if mused[n] {
			continue
		}
		mused[n] = true
		mix = append(mix, BigChannel{Name: n, Group: mixGroups[r.Intn(len(mixGroups))], Cat: src.Cat})
	}
	for len(mix) < 400 {
		cat := bigCats[r.Intn(len(bigCats))]
		ch := BigChannel{Name: bigName(r, cat, mused), Group: mixGroups[r.Intn(len(mixGroups))], Cat: cat}
		if r.Intn(10) < 5 {
			ch.ID = fmt.Sprintf("mix.%04d", len(mix))
		}
		mix = append(mix, ch)
	}
	big = append(big, a1...)
	mix = append(mix, a2...)
	return big, mix
}

// stream is the address a playlist gives the channel: a made-up one on host,
// or, for a station with a stream address of its own, that one.
func (c BigChannel) stream(host string, i int) string {
	if c.URL != "" {
		return c.URL
	}
	return fmt.Sprintf("https://%s/live/%d.m3u8", host, i)
}

func m3u(chs []BigChannel, host string) []byte {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i, c := range chs {
		b.WriteString("#EXTINF:-1")
		if c.ID != "" {
			fmt.Fprintf(&b, " tvg-id=%q", c.ID)
		}
		if c.Chno > 0 {
			fmt.Fprintf(&b, " tvg-chno=%q", fmt.Sprint(c.Chno))
		}
		if c.Radio {
			b.WriteString(` tvg-type="radio"`)
		}
		fmt.Fprintf(&b, " tvg-name=%q group-title=%q,%s\n%s\n", c.Name, c.Group, c.Name, c.stream(host, i))
	}
	return []byte(b.String())
}

// AddBigData puts the two playlists, a Netcast source file for each and a
// guide source that points at guideURL into the mock box's files.
func (c *Client) AddBigData(guideURL string) {
	big, mix := BigCatalogue()
	c.mu.Lock()
	defer c.mu.Unlock()
	f := c.boxFiles()
	origin := guideURL
	if i := strings.Index(guideURL, "://"); i >= 0 {
		if j := strings.Index(guideURL[i+3:], "/"); j >= 0 {
			origin = guideURL[:i+3+j]
		}
	}
	small := SmallList()
	f["/etc/enigma2/netcastserver_bigdata.json"] = []byte(fmt.Sprintf(`{"serverlist":[
		{"id":"bigtv","name":"Big IPTV","mainUrl":"https://big.example/all.m3u","mediatype":"playlist_live","desc":"1500 channels"},
		{"id":"mixtv","name":"Mixed Streams","mainUrl":"https://mix.example/mix.m3u","mediatype":"playlist_live","desc":"400 channels"},
		{"id":"smalltv","name":"Small Local TV","mainUrl":"https://small.example/small.m3u","mediatype":"playlist_live","desc":"%d channels with numbers"},
		{"id":"radiotv","name":"Made-up Radio","mainUrl":"https://radio.example/radio.m3u","mediatype":"playlist_radio","desc":"%d stations that name their song"},
		{"id":"failtv","name":"Broken Source","mainUrl":%q,"mediatype":"playlist_live","desc":"answers 503"}]}`,
		len(small), len(Radio(origin)), origin+"/fail.m3u"))
	f["/data/Netcast/server/playlist_netcastserver_bigtv"] = m3u(big, "big.example")
	f["/data/Netcast/server/playlist_netcastserver_mixtv"] = m3u(mix, "mix.example")
	f["/data/Netcast/server/playlist_netcastserver_smalltv"] = m3u(small, "small.example")
	f["/data/Netcast/server/playlist_netcastserver_radiotv"] = m3u(Radio(origin), "radio.example")
	f["/etc/enigma2/netcastepg_bigdata.json"] = []byte(fmt.Sprintf(`{"entrys":[{"id":"bigguide","name":"Big guide (a week)","url":%q}]}`, guideURL))
}

// BigGuide is the XMLTV file for the channels of the catalogue that have a
// guide id and sit in the first 450 of the big list or in the mixed list: a
// week of made-up programmes from yesterday on, gzipped, in Berlin time.
func BigGuide(now time.Time) []byte {
	big, mix := BigCatalogue()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		loc = time.UTC
	}
	day := time.Date(now.In(loc).Year(), now.In(loc).Month(), now.In(loc).Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -1)
	end := day.AddDate(0, 0, 8)
	var chs []BigChannel
	for i, c := range big {
		if c.ID != "" && i < 450 {
			chs = append(chs, c)
		}
	}
	for _, c := range mix {
		if c.ID != "" {
			chs = append(chs, c)
		}
	}
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	esc := func(s string) string {
		var e bytes.Buffer
		xml.EscapeText(&e, []byte(s))
		return e.String()
	}
	fmt.Fprint(zw, `<?xml version="1.0" encoding="UTF-8"?>`+"\n<tv generator-info-name=\"dreamhub-mock\">\n")
	for _, c := range chs {
		fmt.Fprintf(zw, "<channel id=%q><display-name>%s</display-name></channel>\n", c.ID, esc(c.Name))
	}
	ids := make([]BigChannel, len(chs))
	copy(ids, chs)
	sort.Slice(ids, func(i, j int) bool { return ids[i].ID < ids[j].ID })
	for n, c := range ids {
		r := rand.New(rand.NewSource(int64(1000 + n)))
		titles := bigTitles[c.Cat]
		for t := day.Add(time.Duration(r.Intn(60)) * time.Minute); t.Before(end); {
			d := time.Duration(30+15*r.Intn(7)) * time.Minute // 30 to 120 minutes
			title := titles[r.Intn(len(titles))]
			if r.Intn(3) == 0 {
				title += fmt.Sprintf(" – Folge %d", 1+r.Intn(60))
			}
			fmt.Fprintf(zw, "<programme start=\"%s\" stop=\"%s\" channel=%q><title>%s</title></programme>\n",
				t.Format("20060102150405 -0700"), t.Add(d).Format("20060102150405 -0700"), c.ID, esc(title))
			t = t.Add(d)
		}
	}
	fmt.Fprint(zw, "</tv>\n")
	zw.Close()
	return b.Bytes()
}

// BigGuideHandler serves BigGuide at any path; the guide is made once an hour.
func BigGuideHandler() http.Handler {
	var (
		mu     sync.Mutex
		cached []byte
		at     time.Time
	)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if cached == nil || time.Since(at) > time.Hour {
			cached, at = BigGuide(time.Now()), time.Now()
		}
		body := cached
		mu.Unlock()
		w.Header().Set("Content-Type", "application/gzip")
		w.Write(body)
	})
}
