package feeds

import (
	"bytes"
	"compress/gzip"
	"encoding/xml"
	"fmt"
	"sort"
	"strconv"
	"time"
)

// Programme is one broadcast. Times are instants; the file always holds UTC.
type Programme struct {
	Channel  string // Channel.ID
	Start    time.Time
	Stop     time.Time
	Title    string
	Desc     string
	Category string
	Lang     string // language of title and description, e.g. "de"; empty for none

	// Added by the optional enrichment (docs/archive/PLAN_FEEDS.md, F5); all empty
	// without it.
	MoreCategories []string // further genres, after Category
	Icon           string   // absolute address of a poster a player can reach
	Season         int      // with Episode: 1-based; 0 for none
	Episode        int
}

// xmltvTime is XMLTV's format; the zone is always written, as +0000.
const xmltvTime = "20060102150405 -0700"

// Guide writes an XMLTV file with the channels of entries (each once, in the
// order of first appearance) and the programmes of those channels, sorted by
// channel and start. A programme of a channel that is not listed, one without
// a title, and one that ends before it starts is left out; a gap between two
// programmes stays a gap.
func Guide(entries []Entry, progs []Programme, generator string) []byte {
	var b bytes.Buffer
	b.WriteString(xml.Header)
	b.WriteString(`<tv`)
	if generator != "" {
		b.WriteString(` generator-info-name="` + esc(generator) + `"`)
	}
	b.WriteString(">\n")

	order := map[string]int{}
	for _, e := range entries {
		c := e.Channel
		if c.ID == "" || clean(c.URL) == "" { // not in the playlist, so no guide for it
			continue
		}
		if _, ok := order[c.ID]; ok {
			continue
		}
		order[c.ID] = len(order)
		b.WriteString(`  <channel id="` + esc(c.ID) + `">` + "\n")
		b.WriteString(`    <display-name>` + esc(clean(c.Name)) + `</display-name>` + "\n")
		// The channel number as a second name: Plex, Jellyfin and Emby match
		// a tuner's GuideNumber (X6) and tvg-chno to the guide by it; players
		// show the first name.
		if c.Number > 0 {
			b.WriteString(`    <display-name>` + strconv.Itoa(c.Number) + `</display-name>` + "\n")
		}
		if c.Logo != "" {
			b.WriteString(`    <icon src="` + esc(clean(c.Logo)) + `"/>` + "\n")
		}
		b.WriteString("  </channel>\n")
	}

	keep := make([]Programme, 0, len(progs))
	for _, p := range progs {
		if _, ok := order[p.Channel]; !ok || clean(p.Title) == "" || !p.Stop.After(p.Start) {
			continue
		}
		keep = append(keep, p)
	}
	sort.SliceStable(keep, func(i, j int) bool {
		a, c := keep[i], keep[j]
		if oa, oc := order[a.Channel], order[c.Channel]; oa != oc {
			return oa < oc
		}
		return a.Start.Before(c.Start)
	})
	for _, p := range keep {
		b.WriteString(`  <programme start="` + p.Start.UTC().Format(xmltvTime) +
			`" stop="` + p.Stop.UTC().Format(xmltvTime) + `" channel="` + esc(p.Channel) + `">` + "\n")
		lang := ""
		if p.Lang != "" {
			lang = ` lang="` + esc(p.Lang) + `"`
		}
		b.WriteString(`    <title` + lang + `>` + esc(clean(p.Title)) + `</title>` + "\n")
		if d := clean(p.Desc); d != "" {
			b.WriteString(`    <desc` + lang + `>` + esc(d) + `</desc>` + "\n")
		}
		seenCat := map[string]bool{}
		for _, c := range append([]string{p.Category}, p.MoreCategories...) {
			if c = clean(c); c != "" && !seenCat[c] {
				seenCat[c] = true
				b.WriteString(`    <category` + lang + `>` + esc(c) + `</category>` + "\n")
			}
		}
		if ic := clean(p.Icon); ic != "" {
			b.WriteString(`    <icon src="` + esc(ic) + `"/>` + "\n")
		}
		if p.Season > 0 && p.Episode > 0 {
			// xmltv_ns counts from zero; onscreen is what a viewer reads.
			fmt.Fprintf(&b, "    <episode-num system=\"xmltv_ns\">%d.%d.</episode-num>\n", p.Season-1, p.Episode-1)
			fmt.Fprintf(&b, "    <episode-num system=\"onscreen\">S%02dE%02d</episode-num>\n", p.Season, p.Episode)
		}
		b.WriteString("  </programme>\n")
	}
	b.WriteString("</tv>\n")
	return b.Bytes()
}

// Gzip compresses a file for epg.xml.gz. The same input gives the same bytes
// (no name and no time in the header), so an ETag over it stays steady.
func Gzip(data []byte) []byte {
	var b bytes.Buffer
	w, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
	w.Write(data)
	w.Close()
	return b.Bytes()
}

func esc(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}
