package mock

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// What the rework of the IPTV page (docs/IPTV_REWORK.md) needs on top of the
// two big lists, all of it invented and the same on every run:
//
//   - twelve channels that sit in three lists, one of them under another
//     spelling ("HD", capitals, a space), two of them without a guide id in one
//     list so only the name can match them, and two pairs that look alike but
//     are different channels (a "2" at the end) — the matching must join the
//     first and leave the second apart;
//   - a small list under 200 channels with channel numbers (tvg-chno) that do
//     not follow the alphabet;
//   - radio stations whose streams name the song they play (ICY);
//   - a source that answers 503.

// anchorNames: the shared channels. [0] is the name in the big list, [1] in
// the mixed list, [2] in the small list. An empty id means the list gives none.
var anchorNames = []struct {
	Name         [3]string
	ID           [3]string
	Group, Cat   string
	Chno         int // in the small list
	DifferentOne bool
}{
	{[3]string{"Alpen Journal", "Alpen Journal HD", "ALPEN JOURNAL"}, [3]string{"anchor.01", "anchor.01", "anchor.01"}, "Anker | News", "News", 4, false},
	{[3]string{"Donau Sport", "Donau Sport HD", "Donau  Sport"}, [3]string{"anchor.02", "anchor.02", "anchor.02"}, "Anker | Sport", "Sport", 7, false},
	{[3]string{"Mond Kino", "Mond Kino", "Mond Kino HD"}, [3]string{"anchor.03", "anchor.03", ""}, "Anker | Movies", "Movies", 12, false},
	{[3]string{"Stern Kids", "Stern Kids HD", "Stern Kids"}, [3]string{"anchor.04", "anchor.04", "anchor.04"}, "Anker | Kids", "Kids", 2, false},
	{[3]string{"Rhein Doku", "RHEIN DOKU", "Rhein Doku HD"}, [3]string{"", "", "anchor.05"}, "Anker | Documentary", "Documentary", 9, false},
	{[3]string{"Adria Musik", "Adria Musik HD", "Adria Musik"}, [3]string{"anchor.06", "anchor.06", "anchor.06"}, "Anker | Music", "Music", 15, false},
	{[3]string{"Café Regional", "Cafe Regional", "Café Regional HD"}, [3]string{"anchor.07", "anchor.07", "anchor.07"}, "Anker | Regional", "Regional", 21, false},
	{[3]string{"Nord Show", "Nord Show HD", "Nord Show"}, [3]string{"anchor.08", "anchor.08", "anchor.08"}, "Anker | Entertainment", "Entertainment", 3, false},
	{[3]string{"Berg Natur", "Berg Natur", "Berg Natur HD"}, [3]string{"anchor.09", "anchor.09", "anchor.09"}, "Anker | Documentary", "Documentary", 18, false},
	{[3]string{"Wald Aktuell", "Wald Aktuell HD", "Wald Aktuell"}, [3]string{"anchor.10", "anchor.10", "anchor.10"}, "Anker | News", "News", 5, false},
	// look-alikes that are NOT the same channel: another guide id, a number in the name
	{[3]string{"Sonnen Kino", "Sonnen Kino 2", "Sonnen Kino"}, [3]string{"anchor.11", "anchor.12", "anchor.11"}, "Anker | Movies", "Movies", 30, true},
	{[3]string{"Hafen News", "Hafen News 2", "Hafen News"}, [3]string{"anchor.13", "anchor.14", "anchor.13"}, "Anker | News", "News", 31, true},
}

func anchors() (inBig, inMix, inSmall []BigChannel) {
	for _, a := range anchorNames {
		inBig = append(inBig, BigChannel{ID: a.ID[0], Name: a.Name[0], Group: a.Group, Cat: a.Cat})
		inMix = append(inMix, BigChannel{ID: a.ID[1], Name: a.Name[1], Group: a.Group, Cat: a.Cat})
		inSmall = append(inSmall, BigChannel{ID: a.ID[2], Name: a.Name[2], Group: a.Group, Cat: a.Cat, Chno: a.Chno})
	}
	return
}

// SmallList is a list under 200 channels (the anchors and 130 more, 142 in
// all) whose channel numbers do not follow the alphabet.
func SmallList() []BigChannel {
	_, _, out := anchors()
	used := map[string]bool{}
	for _, c := range out {
		used[c.Name] = true
	}
	taken := map[int]bool{}
	for _, c := range out {
		taken[c.Chno] = true
	}
	n := 0
	for chno := 1; len(out) < 142; chno++ {
		if taken[chno] {
			continue
		}
		cat := bigCats[(chno*7)%len(bigCats)]
		suf := bigSuffix[cat]
		name := "Lokal " + bigPrefix[(chno*11)%len(bigPrefix)] + " " + suf[(chno*3)%len(suf)]
		for i := 2; used[name]; i++ {
			name = fmt.Sprintf("%s %d", strings.TrimRight(name, " 0123456789"), i)
		}
		used[name] = true
		ch := BigChannel{Name: name, Group: "Lokal | " + cat, Cat: cat, Chno: chno}
		if n%2 == 0 {
			ch.ID = fmt.Sprintf("small.%04d", n)
		}
		out = append(out, ch)
		n++
	}
	return out
}

var radioStations = []string{"Radio Alpenglühen", "Donau FM", "Rhein Rock", "Café Jazz", "Stern Klassik", "Nord Welle", "Adria Beach", "Berg Folk",
	"Wald Klang", "Mond Lounge", "Hafen Hits", "Sonnen Pop", "Münchner Volksmusik", "Zürcher Chill", "Küsten Oldies", "Insel Sound",
	"Lagune Dance", "Tal Radio", "Morgen Magazin", "Abend Talk", "Silber Soul", "Gold Gold", "Blau Blues", "Rot Reggae", "Kaiser Klassik",
	"Themse Talk", "Seine Chanson", "Rock & Roll Radio", "News Funk", "Sport Funk"}

// Radio returns the stations of the made-up radio list; each one's stream is
// the mock's ICY endpoint under origin (see BigHandler). The last two give no
// title, like a station that sends none.
func Radio(origin string) []BigChannel {
	out := make([]BigChannel, 0, len(radioStations))
	for i, n := range radioStations {
		out = append(out, BigChannel{Name: n, Group: "Radio | " + []string{"Pop", "Rock", "Klassik", "Information"}[i%4], Cat: "Music", Radio: true,
			URL: fmt.Sprintf("%s/radio/%d", origin, i)})
	}
	return out
}

var radioSongs = []string{"Hinter den Bergen – Alpenglühen", "Blaue Stunde – Donauwellen", "Nachtzug nach Süden – Die Lagunen", "Sommerregen – Café Jazz Trio",
	"Wir tanzen im Morgenlicht – Sonnenkind", "Rock & Roll bis zum Morgen – Kaiser Band", "Stille Nacht am Hafen – Seemannschor"}

// RadioTitle is what station i is playing at t: a song for 90 seconds, then
// the next; "" for the two stations that send no title.
func RadioTitle(i int, t time.Time) string {
	if i >= len(radioStations)-2 {
		return ""
	}
	return radioSongs[(int(t.Unix()/90)+i)%len(radioSongs)]
}

// BigHandler serves what the made-up catalogue points at: the guide
// (any path but the ones below), the radio streams under /radio/<n> and a
// source that answers 503 at /fail.m3u.
func BigHandler() http.Handler {
	guide := BigGuideHandler()
	mux := http.NewServeMux()
	mux.HandleFunc("/fail.m3u", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
	})
	mux.HandleFunc("/radio/", func(w http.ResponseWriter, r *http.Request) {
		var i int
		if _, err := fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/radio/"), "%d", &i); err != nil || i < 0 || i >= len(radioStations) {
			http.NotFound(w, r)
			return
		}
		serveICY(w, r, i)
	})
	mux.Handle("/", guide)
	return mux
}

// icyEvery: audio bytes between two metadata blocks.
const icyEvery = 8192

// serveICY plays a station: filler bytes that stand for audio and, if the
// client asked for it (Icy-MetaData: 1), a metadata block every icyEvery bytes
// with StreamTitle. The answer ends when the client goes; it paces itself so
// a reader that takes a title and leaves costs nothing.
func serveICY(w http.ResponseWriter, r *http.Request, i int) {
	w.Header().Set("Content-Type", "audio/mpeg")
	w.Header().Set("icy-name", radioStations[i])
	withMeta := r.Header.Get("Icy-MetaData") == "1"
	if withMeta {
		w.Header().Set("icy-metaint", fmt.Sprint(icyEvery))
	}
	fl, _ := w.(http.Flusher)
	audio := make([]byte, icyEvery)
	for n := 0; ; n++ {
		if _, err := w.Write(audio); err != nil {
			return
		}
		if withMeta {
			if _, err := w.Write(icyBlock(RadioTitle(i, time.Now()))); err != nil {
				return
			}
		}
		if fl != nil {
			fl.Flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(40 * time.Millisecond):
		}
	}
}

// icyBlock is one metadata block: a length byte in units of 16, then
// StreamTitle='…'; padded with zeros. No title: a single zero byte.
func icyBlock(title string) []byte {
	if title == "" {
		return []byte{0}
	}
	body := []byte("StreamTitle='" + strings.ReplaceAll(title, "'", " ") + "';")
	units := (len(body) + 15) / 16
	out := make([]byte, 1+units*16)
	out[0] = byte(units)
	copy(out[1:], body)
	return out
}
