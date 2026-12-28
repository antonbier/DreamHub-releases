// Package bigdata is the made-up big library for the library rework's
// gates (docs/LIBRARY_MODEL.md, "Performance budget"): a deterministic
// generator of up to 100 000 films and series, a switch that pauses the
// network of a mock server, a count of requests in flight, and the helpers
// that measure heap use. Nothing here is real; the same index gives the
// same item every run.
//
// The Plex-shaped and the Jellyfin-shaped mock servers (internal/plex/mock,
// internal/jellyfin/mock, file bigdata.go in each) are built on it.
package bigdata

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"sync"
)

// DefaultCount is the size DREAMHUB_MOCK_BIGDATA=1 stands for: the number of
// items of each kind (films, series) the big mocks generate.
const DefaultCount = 50000

// EnvVar switches the big data on. "1" means DefaultCount of each kind, a
// larger number is the count of each kind.
const EnvVar = "DREAMHUB_MOCK_BIGDATA"

// FromEnv returns the count of each kind asked for by DREAMHUB_MOCK_BIGDATA,
// or 0 when it is not set.
func FromEnv() int {
	v := os.Getenv(EnvVar)
	if v == "" || v == "0" {
		return 0
	}
	if v == "1" {
		return DefaultCount
	}
	if n, err := strconv.Atoi(v); err == nil && n > 1 {
		return n
	}
	return DefaultCount
}

// Entry is one generated title in the neutral form both mocks start from.
type Entry struct {
	N        int // index inside its kind, 0-based
	Show     bool
	Title    string
	Year     int
	Added    int64 // Unix seconds, newest first with a rising index... see Film
	Genres   []string
	Rating   float64
	Minutes  int64 // film length; 0 for a series
	Seasons  int   // series only
	Episodes int   // series only: episodes in all
	Watched  bool  // a film played, or a series with every episode seen
	Offset   int64 // ms into a started film
	IDs      map[string]string
}

var (
	first = []string{"Café", "Münchner", "Zürcher", "Küsten", "Alpen", "Nord", "Rhein", "Donau", "Adria", "Seine", "Mond",
		"Stern", "Sonnen", "Wald", "Berg", "Insel", "Blau", "Rot", "Gold", "Silber", "Kaiser", "Lagune", "Hafen", "Morgen", "Abend", "Èté", "Ångström"}
	second = []string{"Nacht", "Express", "Geheimnis", "Spur", "Brücke", "Fahrt", "Zeit", "Welt", "Traum", "Legende", "Rückkehr", "Schatten",
		"Rennen", "Sommer", "Winter", "Erbe", "Grenze", "Stille", "Fall", "Tor"}
	genres = []string{"Drama", "Comedy", "Thriller", "Action", "Sci-Fi", "Mystery", "War", "Fantasy", "Documentary", "Animation", "Crime", "Romance"}
)

// A fixed point in time for the generated "added" dates (2026-10-01 UTC);
// no clock is read, so the data never changes.
const baseAdded = 1790812800

// Film is the n-th made-up film. Titles are unique: the number is part of
// the title the way a numbered sequel is, so any two items sort apart.
func Film(n int) Entry {
	e := entry(n, false)
	e.Minutes = int64(75 + n%100)
	e.Watched = n%5 == 0
	if n%23 == 0 {
		e.Offset, e.Watched = int64(600+n%3000)*1000, false
	}
	return e
}

// Show is the n-th made-up series.
func Show(n int) Entry {
	e := entry(n, true)
	e.Seasons = 1 + n%6
	e.Episodes = e.Seasons * (6 + n%8)
	e.Watched = n%7 == 0
	return e
}

func entry(n int, show bool) Entry {
	title := first[n%len(first)] + " " + second[(n/len(first))%len(second)] + " " + strconv.Itoa(n+1)
	if n%11 == 0 {
		title = "The " + title
	}
	kind := "f"
	if show {
		kind = "s"
	}
	return Entry{
		N: n, Show: show, Title: title, Year: 1950 + (n*7)%76,
		Added:  baseAdded - int64(n)*600,
		Genres: []string{genres[n%len(genres)], genres[(n/3+5)%len(genres)]},
		Rating: float64(30+(n*13)%70) / 10,
		IDs:    map[string]string{"tmdb": kind + strconv.Itoa(1000000+n), "imdb": fmt.Sprintf("tt%07d", n+1)},
	}
}

// Net is the network of one mock server. Pause makes every call wait, as a
// server does behind a cable that was pulled with the connection still open;
// Resume lets them go on. It also counts the requests in flight, so a test
// can say "never more than two at a time".
type Net struct {
	mu       sync.Mutex
	paused   chan struct{} // non-nil while paused; closed on Resume
	inflight int
	peak     int
	calls    int
}

// Pause stops answering until Resume. Calls already running finish.
func (n *Net) Pause() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.paused == nil {
		n.paused = make(chan struct{})
	}
}

// Resume answers the waiting calls.
func (n *Net) Resume() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.paused != nil {
		close(n.paused)
		n.paused = nil
	}
}

// Enter starts one request: it waits while the net is paused (and returns
// the context's error if the caller gives up) and counts it in flight. The
// caller calls the returned function when the answer is done.
func (n *Net) Enter(ctx context.Context) (func(), error) {
	n.mu.Lock()
	ch := n.paused
	n.mu.Unlock()
	if ch != nil {
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	n.mu.Lock()
	n.inflight++
	n.calls++
	if n.inflight > n.peak {
		n.peak = n.inflight
	}
	n.mu.Unlock()
	return func() {
		n.mu.Lock()
		n.inflight--
		n.mu.Unlock()
	}, nil
}

// Stats returns the number of requests served and the most that were in
// flight at one moment.
func (n *Net) Stats() (calls, peakInFlight int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.calls, n.peak
}

// Page returns the half-open range [start, start+size) of a list of total
// items, clamped to it. A size of 0 or less means the rest.
func Page(total, start, size int) (from, to int) {
	if start < 0 {
		start = 0
	}
	if start > total {
		start = total
	}
	to = total
	if size > 0 && start+size < total {
		to = start + size
	}
	return start, to
}
