package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

type xtVOD struct {
	Num      int    `json:"num"`
	Name     string `json:"name"`
	Type     string `json:"stream_type"`
	ID       int    `json:"stream_id"`
	Icon     string `json:"stream_icon"`
	Category string `json:"category_id"`
	Ext      string `json:"container_extension"`
	Added    string `json:"added"`
}

type xtSeries struct {
	Name     string `json:"name"`
	ID       int    `json:"series_id"`
	Category string `json:"category_id"`
	Cover    string `json:"cover"`
}

type xtCat struct {
	ID   string `json:"category_id"`
	Name string `json:"category_name"`
}

// recordingsBox is the mock box with two episodes of a series in a
// SerienRecorder-style folder, next to its films (Inselherz, Tatort).
func recordingsBox() *mock.Client {
	m := mock.New()
	ep := func(file, title, desc, at string) {
		base := mock.Root + "Serien/The Rookie/" + file
		m.FS.Put(base+".ts", "episode "+file)
		m.FS.Put(base+".ts.meta", "1:0:19:2B66:3F2:1:C00000:0:0:0:\n"+title+"\n"+desc+"\n"+at+"\n")
	}
	ep("20260101 2015 - Sat.1 - The Rookie", "The Rookie", "Staffel 2, Folge 6 - Lawine", "1767294900")
	ep("20251225 2015 - Sat.1 - The Rookie", "The Rookie", "Staffel 2, Folge 5 - Absturz", "1766690100")
	if m.RecordingLengths == nil {
		m.RecordingLengths = map[string]string{}
	}
	m.RecordingLengths[mock.Root+"Serien/The Rookie/20260101 2015 - Sat.1 - The Rookie.ts"] = "45:10"
	return m
}

// X3: a feed without recordings offers no films or series, and its
// recording addresses are the door's 404 — also for a recording that exists.
func TestXtreamRecordings_OffByDefault(t *testing.T) {
	e := newEnvWith(t, recordingsBox())
	f := e.builtFeed(t, `{"name":"x","boxes":[{"box":"main"}]}`)
	user := itoa(f.ID)
	for _, a := range []string{"get_vod_categories", "get_vod_streams", "get_series_categories", "get_series"} {
		if _, b := e.do(t, "GET", xtreamPath("player_api.php", user, f.Key, "action", a), "", nil); strings.TrimSpace(string(b)) != "[]" {
			t.Errorf("%s: %s", a, b)
		}
	}
	if _, b := e.do(t, "GET", xtreamPath("player_api.php", user, f.Key, "action", "get_vod_info", "vod_id", "1"), "", nil); strings.Contains(string(b), "Tatort") {
		t.Errorf("get_vod_info: %s", b)
	}

	// The same box through a feed with recordings has them; their ids are
	// refused by the feed without.
	g := e.builtFeed(t, `{"name":"y","recordings":true,"boxes":[{"box":"main"}]}`)
	var films []xtVOD
	e.json(t, "GET", xtreamPath("player_api.php", itoa(g.ID), g.Key, "action", "get_vod_streams"), "", nil, 200, &films)
	if len(films) == 0 {
		t.Fatal("no films with recordings on")
	}
	for _, p := range []string{
		"/movie/" + user + "/" + f.Key + "/" + strconv.Itoa(films[0].ID) + ".ts",
		"/movie/" + itoa(g.ID) + "/" + f.Key + "/" + strconv.Itoa(films[0].ID) + ".ts",
		"/movie/" + user + "/" + g.Key + "/" + strconv.Itoa(films[0].ID) + ".ts",
	} {
		if resp, _ := e.getNoRedirect(t, "GET", p); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", p, resp.StatusCode)
		}
	}
}

// X3: a wrong login on /movie/ and /series/ is the door's one 404, the same
// as an unknown id; nothing in the answer tells them apart.
func TestXtreamRecordings_LoginSaysNothingAboutWhy(t *testing.T) {
	e := newEnvWith(t, recordingsBox())
	f := e.builtFeed(t, `{"name":"x","recordings":true,"boxes":[{"box":"main"}]}`)
	var films []xtVOD
	e.json(t, "GET", xtreamPath("player_api.php", itoa(f.ID), f.Key, "action", "get_vod_streams"), "", nil, 200, &films)
	if len(films) == 0 {
		t.Fatal("no films")
	}
	id := strconv.Itoa(films[0].ID)
	normalize := func(b []byte) string {
		s := string(b)
		if i := strings.Index(s, `"requestId"`); i >= 0 {
			return s[:i]
		}
		return s
	}
	var door string
	for _, p := range []string{
		"/movie/" + itoa(f.ID) + "/AAAAAAAAAAAAAAAAAAAAAA/" + id + ".ts",
		"/movie/" + itoa(f.ID+1) + "/" + f.Key + "/" + id + ".ts",
		"/movie/" + itoa(f.ID) + "/short/" + id + ".ts",
		"/series/" + itoa(f.ID) + "/AAAAAAAAAAAAAAAAAAAAAA/" + id + ".ts",
		"/movie/" + itoa(f.ID) + "/" + f.Key + "/999999999.ts",
		"/movie/" + itoa(f.ID) + "/" + f.Key + "/abc.ts",
		"/movie/" + itoa(f.ID) + "/" + f.Key + "/../../etc/passwd",
		// A film is not an episode.
		"/series/" + itoa(f.ID) + "/" + f.Key + "/" + id + ".ts",
	} {
		resp, b := e.getNoRedirect(t, "GET", p)
		if resp.StatusCode == http.StatusTemporaryRedirect || resp.StatusCode == http.StatusMovedPermanently {
			continue // the router cleans the path before any handler sees it
		}
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d %s", p, resp.StatusCode, b)
			continue
		}
		if door == "" {
			door = normalize(b)
		} else if normalize(b) != door {
			t.Errorf("%s answers differently: %s vs %s", p, b, door)
		}
		if strings.Contains(string(b), f.Key) {
			t.Errorf("%s: the answer repeats the key", p)
		}
	}
}

// X3: the recordings as films and series — folders become categories, a
// recording with a season and episode an episode of its series — and the
// video with Range, so a player can seek.
func TestXtreamRecordings_FilmsAndSeries(t *testing.T) {
	e := newEnvWith(t, recordingsBox())
	f := e.builtFeed(t, `{"name":"Shield","recordings":true,"boxes":[{"box":"main"}]}`)
	user := itoa(f.ID)
	api := func(extra ...string) string { return xtreamPath("player_api.php", user, f.Key, extra...) }

	var vodCats, serCats []xtCat
	e.json(t, "GET", api("action", "get_vod_categories"), "", nil, 200, &vodCats)
	e.json(t, "GET", api("action", "get_series_categories"), "", nil, 200, &serCats)
	names := func(l []xtCat) string {
		var s []string
		for _, c := range l {
			s = append(s, c.Name)
		}
		return strings.Join(s, "|")
	}
	if got := names(vodCats); got != "Tatort|Recordings" && got != "Recordings|Tatort" {
		t.Errorf("film categories: %s", got)
	}
	if got := names(serCats); got != "Serien/The Rookie" {
		t.Errorf("series categories: %s", got)
	}

	var films []xtVOD
	e.json(t, "GET", api("action", "get_vod_streams"), "", nil, 200, &films)
	byName := map[string]xtVOD{}
	for i, m := range films {
		if m.Type != "movie" || m.Ext != "ts" || m.ID <= 0 || m.Num != i+1 || m.Category == "" || m.Added == "" {
			t.Errorf("film %d: %+v", i, m)
		}
		byName[m.Name] = m
	}
	tatort, ok := byName["Tatort: Borowski und das Haus am Meer"]
	if !ok || len(films) != 2 {
		t.Fatalf("films: %+v", films)
	}
	if _, ok := byName["The Rookie"]; ok {
		t.Error("an episode is listed as a film")
	}
	for _, m := range films {
		if strings.Contains(m.Name, "Mias Mantel") || strings.Contains(m.Name, "Alte Doku") {
			t.Errorf("not a recording, or in the trash: %s", m.Name)
		}
	}
	// The poster next to the recording, served without a login.
	if !strings.Contains(tatort.Icon, "/feeds/"+f.Key+"/cover/") {
		t.Fatalf("Tatort's icon: %q", tatort.Icon)
	}
	u, _ := url.Parse(tatort.Icon)
	if resp, _ := e.do(t, "GET", u.Path, "", nil); resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" {
		t.Errorf("cover: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if resp, _ := e.do(t, "GET", "/feeds/"+f.Key+"/cover/12345.jpg", "", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown cover: %d", resp.StatusCode)
	}
	// A category filter.
	var one []xtVOD
	e.json(t, "GET", api("action", "get_vod_streams", "category_id", tatort.Category), "", nil, 200, &one)
	if len(one) != 1 || one[0].ID != tatort.ID {
		t.Errorf("category %s: %+v", tatort.Category, one)
	}

	var info struct {
		Info struct {
			Name  string `json:"name"`
			Image string `json:"movie_image"`
			Date  string `json:"releasedate"`
			Secs  int    `json:"duration_secs"`
		} `json:"info"`
		Data struct {
			ID  int    `json:"stream_id"`
			Ext string `json:"container_extension"`
		} `json:"movie_data"`
	}
	e.json(t, "GET", api("action", "get_vod_info", "vod_id", strconv.Itoa(tatort.ID)), "", nil, 200, &info)
	if info.Info.Name != tatort.Name || info.Data.ID != tatort.ID || info.Data.Ext != "ts" || info.Info.Date != "2026-09-21" || info.Info.Image != tatort.Icon {
		t.Errorf("vod info: %+v", info)
	}

	var series []xtSeries
	e.json(t, "GET", api("action", "get_series"), "", nil, 200, &series)
	if len(series) != 1 || series[0].Name != "The Rookie" || series[0].ID <= 0 || series[0].Category != serCats[0].ID {
		t.Fatalf("series: %+v", series)
	}
	var detail struct {
		Seasons []struct {
			Number int `json:"season_number"`
			Count  int `json:"episode_count"`
		} `json:"seasons"`
		Info     struct{ Name string } `json:"info"`
		Episodes map[string][]struct {
			ID      string `json:"id"`
			Episode int    `json:"episode_num"`
			Title   string `json:"title"`
			Season  int    `json:"season"`
			Ext     string `json:"container_extension"`
			Info    struct {
				Secs int `json:"duration_secs"`
			} `json:"info"`
		} `json:"episodes"`
	}
	e.json(t, "GET", api("action", "get_series_info", "series_id", strconv.Itoa(series[0].ID)), "", nil, 200, &detail)
	eps := detail.Episodes["2"]
	if len(detail.Seasons) != 1 || detail.Seasons[0].Number != 2 || detail.Seasons[0].Count != 2 || len(eps) != 2 || detail.Info.Name != "The Rookie" {
		t.Fatalf("series info: %+v", detail)
	}
	if eps[0].Episode != 5 || eps[1].Episode != 6 || eps[0].Season != 2 || eps[1].Ext != "ts" || !strings.Contains(eps[1].Title, "Lawine") || eps[1].Info.Secs != 45*60+10 {
		t.Errorf("episodes: %+v", eps)
	}

	// The video: a film under /movie/, an episode under /series/, with Range.
	resp, b := e.do(t, "GET", "/series/"+user+"/"+f.Key+"/"+eps[1].ID+".ts", "", func(r *http.Request) { r.Header.Set("Range", "bytes=0-6") })
	if resp.StatusCode != http.StatusPartialContent || string(b) != "episode" || resp.Header.Get("Content-Type") != "video/mp2t" {
		t.Errorf("episode: %d %q %s", resp.StatusCode, b, resp.Header.Get("Content-Type"))
	}
	resp, b = e.do(t, "GET", "/movie/"+user+"/"+f.Key+"/"+strconv.Itoa(tatort.ID)+".mp4", "", nil)
	if resp.StatusCode != 200 || string(b) != "recording" {
		t.Errorf("film: %d %q", resp.StatusCode, b)
	}
	// An episode is not a film.
	if resp, _ := e.getNoRedirect(t, "GET", "/movie/"+user+"/"+f.Key+"/"+eps[1].ID+".ts"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("an episode under /movie/: %d", resp.StatusCode)
	}

	// The preview counts them.
	var st struct {
		Recordings int `json:"recordings"`
		Series     int `json:"series"`
	}
	e.json(t, "GET", "/api/v1/stream/feeds/"+itoa(f.ID)+"/status", "", nil, 200, &st)
	if st.Recordings != 4 || st.Series != 1 {
		t.Errorf("status: %+v", st)
	}
	// And the setting is part of the feed.
	var list struct {
		Feeds []json.RawMessage `json:"feeds"`
	}
	e.json(t, "GET", "/api/v1/stream/feeds", "", nil, 200, &list)
	if !strings.Contains(string(list.Feeds[0]), `"recordings":true`) {
		t.Errorf("feed: %s", list.Feeds[0])
	}
}

// X3: a feed that enriches gives a series without a poster on disk TMDB's,
// from the image cache, served for this feed only.
func TestXtreamRecordings_Enriched(t *testing.T) {
	e := newEnvWith(t, recordingsBox())
	e.app.FeedCache.Pause = -1
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"tmdb.apiKey":"k-1","tmdb.enrich":true}}`, nil)
	f := e.builtFeed(t, `{"name":"x","recordings":true,"enrich":true,"boxes":[{"box":"main"}]}`)
	var series []xtSeries
	e.json(t, "GET", xtreamPath("player_api.php", itoa(f.ID), f.Key, "action", "get_series"), "", nil, 200, &series)
	if len(series) != 1 {
		t.Fatalf("series: %+v", series)
	}
	if !strings.Contains(series[0].Cover, "/feeds/"+f.Key+"/art/") {
		t.Fatalf("no poster for %q: %q", series[0].Name, series[0].Cover)
	}
	u, _ := url.Parse(series[0].Cover)
	if resp, _ := e.do(t, "GET", u.Path, "", nil); resp.StatusCode != 200 {
		t.Errorf("poster: %d", resp.StatusCode)
	}
	// The overview fills a plot the recording does not have.
	var detail struct {
		Info struct {
			Plot  string `json:"plot"`
			Genre string `json:"genre"`
		} `json:"info"`
	}
	e.json(t, "GET", xtreamPath("player_api.php", itoa(f.ID), f.Key, "action", "get_series_info", "series_id", strconv.Itoa(series[0].ID)), "", nil, 200, &detail)
	if !strings.Contains(detail.Info.Plot, "John Nolan") || detail.Info.Genre == "" {
		t.Errorf("series info: %+v", detail.Info)
	}
}

// slowRecordingsBox holds every recording-folder read until released: a box
// that is another machine, where the walk takes minutes.
type slowRecordingsBox struct {
	*mock.Client
	release chan struct{}
}

func (s slowRecordingsBox) MovieDir(ctx context.Context, dir string) (webcontrol.MovieFolder, error) {
	select {
	case <-s.release:
	case <-ctx.Done():
		return webcontrol.MovieFolder{}, ctx.Err()
	}
	return s.Client.MovieDir(ctx, dir)
}

// X3: the channels and the guide are served while the recordings are still
// being read — a feed with recordings must not wait on its films to answer
// for its live channels (found on an Unraid host).
func TestFeedRecordings_DoNotHoldBackTheChannels(t *testing.T) {
	box := slowRecordingsBox{Client: recordingsBox(), release: make(chan struct{})}
	e := newEnvWith(t, box)
	e.app.FeedCache.Pause = -1
	f := e.newFeed(t, `{"name":"x","recordings":true,"boxes":[{"box":"main"}]}`)

	done := make(chan struct{})
	go func() { e.app.FeedCache.Refresh(context.Background()); close(done) }()

	// The playlist answers while the walk is still held.
	var resp *http.Response
	var b []byte
	for i := 0; i < 100; i++ {
		resp, b = e.do(t, "GET", "/feeds/"+f.Key+"/playlist.m3u", "", nil)
		if resp.StatusCode == 200 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if resp.StatusCode != 200 || strings.Count(string(b), "#EXTINF") == 0 {
		t.Fatalf("playlist while the recordings are read: %d %s", resp.StatusCode, b)
	}
	select {
	case <-done:
		t.Fatal("the refresh finished before the recordings were released")
	default:
	}

	// Released: the recordings follow.
	close(box.release)
	<-done
	var films []json.RawMessage
	e.json(t, "GET", xtreamPath("player_api.php", itoa(f.ID), f.Key, "action", "get_vod_streams"), "", nil, 200, &films)
	if len(films) == 0 {
		t.Errorf("no films after the walk")
	}
}
