package hubs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

func TestSearchRank(t *testing.T) {
	for _, c := range []struct {
		name, q string
		want    int
	}{
		{"ARD alpha", "ard", 3},
		{"Das Erste (ARD)", "ard", 2},
		{"Bernard TV", "ard", 1},
		{"ZDF", "ard", 0},
		{"Sony One | Action", "action", 2},
	} {
		if got := searchRank(c.name, c.q); got != c.want {
			t.Errorf("searchRank(%q, %q) = %d, want %d", c.name, c.q, got, c.want)
		}
	}
}

// Channels come from the snapshot, once per name, the best match first.
func TestChannels_Search(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	h := &Channels{WC: mock.New(), Store: st}
	ctx := context.Background()
	if err := h.refresh(ctx); err != nil {
		t.Fatal(err)
	}
	seen, _, _ := st.SeenChannels(ctx)
	if len(seen) == 0 {
		t.Fatal("no channels in the mock")
	}
	var name string
	for _, c := range seen {
		if c.Kind == "tv" {
			name = c.Name
			break
		}
	}
	out, err := h.Search(ctx, strings.ToUpper(name))
	if err != nil || len(out) == 0 {
		t.Fatalf("search %q: %v, %v", name, out, err)
	}
	if !strings.HasPrefix(out[0].Path, "/channels?") || !strings.Contains(out[0].Path, "tab=find") {
		t.Errorf("path %q", out[0].Path)
	}
	names := map[string]bool{}
	for _, r := range out {
		if names[strings.ToLower(r.Title)] {
			t.Errorf("%q twice", r.Title)
		}
		names[strings.ToLower(r.Title)] = true
	}
	if none, _ := h.Search(ctx, "zzzzzzzz"); len(none) != 0 {
		t.Errorf("nothing should match: %v", none)
	}
}

// Netcast channels come from the plugin's cached lists.
func TestNetcast_Search(t *testing.T) {
	m := mock.New()
	h := &Netcast{Channels: &Channels{WC: m, Now: func() time.Time { return time.Unix(1, 0) }}}
	ctx := context.Background()

	out, err := h.Search(ctx, "news")
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Title != "One News" || out[0].Subtitle != "Kodi IPTV" {
		t.Fatalf("got %+v", out)
	}
	if !strings.HasPrefix(out[0].Path, "/iptv?") || !strings.Contains(out[0].Path, "source=kodi") || !strings.Contains(out[0].Path, "q=One+News") {
		t.Errorf("path %q", out[0].Path)
	}
	// A source Netcast has not downloaded (LG Channels AT) is not fetched.
	if got, _ := h.Search(ctx, "toon"); len(got) != 1 || got[0].Title != "Toon" {
		t.Errorf("second search: %+v", got)
	}
	if got, _ := h.Search(ctx, "zzzzzzzz"); len(got) != 0 {
		t.Errorf("nothing should match: %+v", got)
	}
}

// A box without the plugin's files has nothing to search.
func TestNetcast_SearchWithoutNetcast(t *testing.T) {
	m := mock.New()
	m.NoBoxFiles = true
	h := &Netcast{Channels: &Channels{WC: m}}
	if out, _ := h.Search(context.Background(), "euronews"); len(out) != 0 {
		t.Errorf("got %+v", out)
	}
}

func TestApps_Search(t *testing.T) {
	h := &Apps{}
	out, err := h.Search(context.Background(), "nextcloud")
	if err != nil || len(out) == 0 {
		t.Fatalf("nextcloud: %v %v", out, err)
	}
	if out[0].Kind != "app" || !strings.HasPrefix(out[0].Path, "/apps") {
		t.Fatalf("result: %+v", out[0])
	}
	if out[0].Perm != perm.System {
		t.Errorf("the Apps page is for admins; the result must say so: %q", out[0].Perm)
	}
	if out, _ := h.Search(context.Background(), "zzzznothing"); len(out) != 0 {
		t.Fatalf("got %v", out)
	}
}

// settingsBox is the mock plus one setup menu with one setting.
type settingsBox struct{ webcontrol.Client }

func (settingsBox) ConfigSections(context.Context) ([]webcontrol.ConfigSection, error) {
	return []webcontrol.ConfigSection{{Key: "usage", Title: "Recording"}}, nil
}
func (settingsBox) ConfigItems(context.Context, string) ([]webcontrol.ConfigItem, error) {
	return []webcontrol.ConfigItem{{Path: "config.usage.x", Label: "Timeshift buffer", Kind: webcontrol.KindBool, Value: true}}, nil
}
func (settingsBox) SetupDefinition(context.Context) ([]webcontrol.SetupSection, error) {
	return nil, nil
}

func TestBoxSettings_Search(t *testing.T) {
	h := &BoxSettings{WC: settingsBox{mock.New()}}
	out, err := h.Search(context.Background(), "timeshift")
	if err != nil || len(out) != 1 {
		t.Fatalf("got %v %v", out, err)
	}
	if out[0].Title != "Timeshift buffer" || out[0].Subtitle != "Recording" || !strings.Contains(out[0].Path, "tab=boxsettings") {
		t.Fatalf("result: %+v", out[0])
	}
	// A box without the settings route has no answer.
	if out, _ := (&BoxSettings{WC: mock.New()}).Search(context.Background(), "timeshift"); len(out) != 0 {
		t.Fatalf("got %v", out)
	}
}

func TestSearchRank_IgnoresAccents(t *testing.T) {
	for _, c := range []struct {
		name, q string
		want    int
	}{
		{"Tatort: Münster", "munster", 2},
		{"Café Royal", "cafe", 3},
		{"Straße", "strasse", 3},
		{"Müller", "MÜL", 3},
	} {
		if got := searchRank(c.name, c.q); got != c.want {
			t.Errorf("searchRank(%q, %q) = %d, want %d", c.name, c.q, got, c.want)
		}
	}
}

func TestTimer_SearchIgnoresAccents(t *testing.T) {
	box := &endedBox{Client: mock.New()}
	h := &Timer{WC: box}
	// "done" is one of endedBox's timers; folding must not break plain matches.
	if out, err := h.Search(context.Background(), "DON"); err != nil || len(out) != 1 {
		t.Fatalf("%v %v", out, err)
	}
	if !foldContains("Café Größe", "cafe grosse") {
		t.Fatal("fold must see through accents")
	}
}

// countingServices counts the Services calls to the box.
type countingServices struct {
	webcontrol.Client
	n int
}

func (c *countingServices) Services(ctx context.Context, ref string) ([]webcontrol.Service, error) {
	c.n++
	return c.Client.Services(ctx, ref)
}

// Every keystroke of the palette is a search: the radio lists are fetched
// from the box once a minute, not once per keystroke (Q2-01).
func TestRadioSearch_ReusesTheBoxsListsForAMinute(t *testing.T) {
	wc := &countingServices{Client: mock.New()}
	now := time.Unix(1_700_000_000, 0)
	h := &Radio{WC: wc, Now: func() time.Time { return now }}
	if _, err := h.Search(context.Background(), "ra"); err != nil {
		t.Fatal(err)
	}
	first := wc.n
	if first == 0 {
		t.Fatal("the first search asked the box nothing")
	}
	for _, q := range []string{"rad", "radi", "radio"} {
		if _, err := h.Search(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	if wc.n != first {
		t.Fatalf("later searches asked the box again: %d calls, want %d", wc.n, first)
	}
	now = now.Add(2 * time.Minute)
	if _, err := h.Search(context.Background(), "radio"); err != nil {
		t.Fatal(err)
	}
	if wc.n != 2*first {
		t.Fatalf("after the minute the lists were not fetched again: %d calls, want %d", wc.n, 2*first)
	}
}

// substringBox answers EPGSearch the box's way: a plain substring of the title.
type substringBox struct {
	webcontrol.Client
	events []webcontrol.EPGEvent
	asked  []string
}

func (b *substringBox) EPGSearch(_ context.Context, q string) ([]webcontrol.EPGEvent, error) {
	b.asked = append(b.asked, q)
	var out []webcontrol.EPGEvent
	for _, e := range b.events {
		if strings.Contains(strings.ToLower(e.Title), strings.ToLower(q)) {
			out = append(out, e)
		}
	}
	return out, nil
}

// Found on a real box: "law order" found the Plex series
// but neither the recordings nor the guide's broadcasts of "Law & Order".
func TestSearchFindsEveryWordNotOnlyThePhrase(t *testing.T) {
	if !foldContains("Law & Order: Special Victims Unit", "law order") || !foldContains("Law & Order", "order LAW") {
		t.Fatal("every word of the query is in the title")
	}
	if foldContains("Law & Order", "law disorderly") || foldContains("Lawn", "law order") {
		t.Fatal("a word that is not in the title must not match")
	}
	box := &substringBox{events: []webcontrol.EPGEvent{
		{ID: 1, Start: 5000, Duration: 600, Title: "Law & Order: Special Victims Unit"},
		{ID: 2, Start: 6000, Duration: 600, Title: "Order of the Phoenix"},
	}}
	h := &Guide{WC: box, Now: func() time.Time { return time.Unix(1000, 0) }}
	out, err := h.Search(context.Background(), "law order")
	if err != nil || len(out) != 1 || out[0].Title != "Law & Order: Special Victims Unit" {
		t.Fatalf("guide search: %v %v", out, err)
	}
	if len(box.asked) != 1 || box.asked[0] != "order" {
		t.Fatalf("the box is asked for the longest word, got %v", box.asked)
	}
}
