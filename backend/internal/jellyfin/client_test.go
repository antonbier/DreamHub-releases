package jellyfin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Answers shaped like a Jellyfin 10.10 server's (BaseItemDto, camel-less
// PascalCase), trimmed to the fields the client reads.
const (
	uid    = "11111111111111111111111111111111"
	libM   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1"
	libS   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa2"
	film   = "cccccccccccccccccccccccccccccc01"
	series = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb1"
	season = "dddddddddddddddddddddddddddddd01"
	ep1    = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeee11"
	ep2    = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeee12"
	key    = "secret-api-key"
)

const viewsJSON = `{"Items":[
 {"Id":"` + libM + `","Name":"Filme","CollectionType":"movies","Type":"CollectionFolder"},
 {"Id":"` + libS + `","Name":"Serien","CollectionType":"tvshows","Type":"CollectionFolder"},
 {"Id":"cccccccccccccccccccccccccccccc99","Name":"Musik","CollectionType":"music","Type":"CollectionFolder"}],"TotalRecordCount":3,"StartIndex":0}`

const filmJSON = `{"Name":"Das Boot","Id":"` + film + `","Type":"Movie","Overview":"U 96.","ProductionYear":1981,
 "RunTimeTicks":89400000000,"CommunityRating":8.4,"OfficialRating":"DE-12","Genres":["Drama","War"],
 "PremiereDate":"1981-09-17T00:00:00.0000000Z","DateCreated":"2024-03-01T10:00:00.0000000Z",
 "ProviderIds":{"Tmdb":"387","Imdb":"tt0082096"},
 "ImageTags":{"Primary":"p1","Logo":"l1"},"BackdropImageTags":["b1"],
 "UserData":{"PlaybackPositionTicks":18000000000,"PlayCount":2,"IsFavorite":false,"Played":true,"Key":"387","LastPlayedDate":"2025-01-02T03:04:05.0000000Z","ItemId":"` + film + `"},
 "MediaSources":[{"Id":"` + film + `","Container":"mkv","Size":9000000000,"Bitrate":9500000,
  "MediaStreams":[{"Type":"Video","Codec":"h264","Height":1080,"IsDefault":true},
   {"Type":"Audio","Codec":"dts","Channels":2,"IsDefault":false},{"Type":"Audio","Codec":"ac3","Channels":6,"IsDefault":true},
   {"Type":"Subtitle","Codec":"subrip"}]}]}`

const seriesJSON = `{"Name":"Dark","Id":"` + series + `","Type":"Series","ProductionYear":2017,"ChildCount":2,"RecursiveItemCount":6,
 "ImageTags":{"Primary":"p"},"UserData":{"Played":false,"PlayCount":0,"PlaybackPositionTicks":0,"UnplayedItemCount":3}}`

const episodesJSON = `{"Items":[
 {"Name":"Geheimnisse","Id":"` + ep2 + `","Type":"Episode","IndexNumber":2,"ParentIndexNumber":1,"SeriesId":"` + series + `","SeasonId":"` + season + `",
  "SeriesName":"Dark","SeasonName":"Staffel 1","SeriesPrimaryImageTag":"p","ImageTags":{"Primary":"still"},"RunTimeTicks":31000000000,
  "UserData":{"Played":false,"PlayCount":0,"PlaybackPositionTicks":6000000000}},
 {"Name":"Anfang","Id":"` + ep1 + `","Type":"Episode","IndexNumber":1,"ParentIndexNumber":1,"SeriesId":"` + series + `","SeasonId":"` + season + `",
  "SeriesName":"Dark","SeasonName":"Staffel 1","SeriesPrimaryImageTag":"p","UserData":{"Played":true,"PlayCount":1,"PlaybackPositionTicks":0}},
 {"Name":"A trailer","Id":"ffffffffffffffffffffffffffffff01","Type":"Trailer"}],"TotalRecordCount":3}`

// fakeServer answers like Jellyfin and records every request.
func fakeServer(t *testing.T) (*httptest.Server, *[]string) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if strings.Contains(r.URL.String(), key) {
			t.Errorf("the key is in the URL: %s", r.URL)
		}
		if r.URL.Path != "/System/Info/Public" && !strings.Contains(r.Header.Get("Authorization"), `Token="`+key+`"`) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		q := r.URL.Query()
		if r.URL.Path != "/System/Info/Public" && r.URL.Path != "/Users" && r.URL.Path != "/System/Info" && r.URL.Path != "/Library/Refresh" &&
			!strings.HasPrefix(r.URL.Path, "/Items/") && !strings.HasPrefix(r.URL.Path, "/Sessions/") && !strings.HasPrefix(r.URL.Path, "/Videos/") &&
			q.Get("userId") != uid {
			t.Errorf("%s without the user id: %s", r.URL.Path, r.URL.RawQuery)
		}
		switch {
		case r.URL.Path == "/System/Info/Public":
			io.WriteString(w, `{"LocalAddress":"http://192.168.1.5:8096","ServerName":"Unraid","Version":"10.10.7","ProductName":"Jellyfin Server","OperatingSystem":"","Id":"srvid","StartupWizardCompleted":true}`)
		case r.URL.Path == "/System/Info":
			io.WriteString(w, `{"ServerName":"Unraid","Version":"10.10.7","Id":"srvid"}`)
		case r.URL.Path == "/Users":
			io.WriteString(w, `[{"Name":"alice","Id":"`+uid+`","HasPassword":true},{"Name":"guest","Id":"22222222222222222222222222222222"}]`)
		case r.URL.Path == "/UserViews":
			io.WriteString(w, viewsJSON)
		case r.URL.Path == "/Items" && q.Get("parentId") == libM:
			// Two pages of one film each, to prove the paging.
			if q.Get("includeItemTypes") != "Movie,Series" || q.Get("recursive") != "true" {
				t.Errorf("library query: %s", r.URL.RawQuery)
			}
			if q.Get("startIndex") == "0" {
				fmt.Fprintf(w, `{"Items":[%s],"TotalRecordCount":2,"StartIndex":0}`, filmJSON)
			} else {
				fmt.Fprintf(w, `{"Items":[{"Name":"Lola rennt","Id":"cccccccccccccccccccccccccccccc02","Type":"Movie"}],"TotalRecordCount":2,"StartIndex":1}`)
			}
		case r.URL.Path == "/Items" && q.Get("ids") == film:
			if !strings.Contains(q.Get("fields"), "MediaSources") {
				t.Errorf("a single item asks for its media sources: %s", r.URL.RawQuery)
			}
			fmt.Fprintf(w, `{"Items":[%s],"TotalRecordCount":1}`, filmJSON)
		case r.URL.Path == "/Items" && q.Get("ids") != "":
			io.WriteString(w, `{"Items":[],"TotalRecordCount":0}`)
		case r.URL.Path == "/Items" && q.Get("parentId") == season:
			io.WriteString(w, episodesJSON)
		case r.URL.Path == "/UserItems/Resume":
			if q.Get("mediaTypes") != "Video" {
				t.Errorf("resume without mediaTypes: %s", r.URL.RawQuery)
			}
			fmt.Fprintf(w, `{"Items":[%s],"TotalRecordCount":1}`, filmJSON)
		case r.URL.Path == "/Shows/NextUp":
			// The same film again plus the series' next episode: dedupe.
			fmt.Fprintf(w, `{"Items":[%s,{"Name":"Anfang","Id":"%s","Type":"Episode","IndexNumber":1}],"TotalRecordCount":2}`, filmJSON, ep1)
		case r.URL.Path == "/Items/"+film+"/Images/Primary", r.URL.Path == "/Items/"+film+"/Images/Logo":
			w.Header().Set("Content-Type", "image/jpeg")
			io.WriteString(w, "JPEGDATA")
		case strings.HasPrefix(r.URL.Path, "/UserPlayedItems/"):
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, `{"PlaybackPositionTicks":0,"PlayCount":1,"Played":true}`)
		case r.URL.Path == "/Library/Refresh":
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/Videos/"+film+"/stream":
			if q.Get("static") != "true" || q.Get("mediaSourceId") != film {
				t.Errorf("the stream must ask for the original file: %s", r.URL.RawQuery)
			}
			if r.Header.Get("Range") != "bytes=100-" {
				t.Errorf("Range must be passed on, got %q", r.Header.Get("Range"))
			}
			w.Header().Set("Content-Range", "bytes 100-109/110")
			w.WriteHeader(http.StatusPartialContent)
			io.WriteString(w, "0123456789")
		case strings.HasPrefix(r.URL.Path, "/Sessions/Playing"):
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if body["ItemId"] != film {
				t.Errorf("report body: %v", body)
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func TestHTTPClient_ServerUsersLibraries(t *testing.T) {
	srv, _ := fakeServer(t)
	c := NewHTTPClient("test")
	conn := Conn{URL: srv.URL, APIKey: key, UserID: uid}
	ctx := context.Background()

	if info, err := c.PublicInfo(ctx, srv.URL); err != nil || info != (ServerInfo{ID: "srvid", Name: "Unraid", Version: "10.10.7", Product: "Jellyfin Server", Kind: ServerJellyfin}) {
		t.Fatalf("public info without a key: %+v %v", info, err)
	}
	if info, err := c.Server(ctx, conn); err != nil || info.Name != "Unraid" {
		t.Fatalf("server: %+v %v", info, err)
	}
	if _, err := c.Server(ctx, Conn{URL: srv.URL, APIKey: "wrong"}); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("a wrong key must be ErrUnauthorized, got %v", err)
	}
	users, err := c.Users(ctx, conn)
	if err != nil || len(users) != 2 || users[0] != (User{ID: uid, Name: "alice"}) {
		t.Fatalf("users: %+v %v", users, err)
	}
	libs, err := c.Libraries(ctx, conn)
	if err != nil || len(libs) != 3 || libs[1] != (Library{ID: libS, Title: "Serien", Kind: KindSeries}) {
		t.Fatalf("libraries: %+v %v", libs, err)
	}
	// Item calls need a chosen user: refused before any request is made.
	if _, err := c.Libraries(ctx, Conn{URL: srv.URL, APIKey: key}); err == nil {
		t.Fatal("libraries without a user must fail")
	}
}

func TestHTTPClient_ItemsPagingAndFields(t *testing.T) {
	srv, calls := fakeServer(t)
	c := NewHTTPClient("test")
	conn := Conn{URL: srv.URL, APIKey: key, UserID: uid}
	ctx := context.Background()

	old := pageSizeForTest(1)
	defer old()
	items, err := c.Items(ctx, conn, libM)
	if err != nil || len(items) != 2 {
		t.Fatalf("items: %d %v (calls %v)", len(items), err, *calls)
	}
	it := items[0]
	if it.ID != film || it.Type != TypeMovie || it.Title != "Das Boot" || it.Year != 1981 || it.Summary != "U 96." {
		t.Errorf("basic fields: %+v", it)
	}
	if it.Duration != 8940000 || it.ViewOffset != 1800000 || !it.Played || !it.Watched() || it.ViewCount != 2 {
		t.Errorf("duration/ticks/watched: %+v", it)
	}
	if it.Rating != 8.4 || it.ContentRating != "DE-12" || len(it.Genres) != 2 || it.Aired != "1981-09-17" || it.ProviderIDs["Tmdb"] != "387" {
		t.Errorf("metadata: %+v", it)
	}
	if it.ThumbID != film || it.ArtID != film || it.LogoID != film {
		t.Errorf("pictures: %+v", it)
	}
	if it.AddedAt != time.Date(2024, 3, 1, 10, 0, 0, 0, time.UTC).Unix() || it.LastViewedAt != time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC).Unix() {
		t.Errorf("times: added %d, last viewed %d", it.AddedAt, it.LastViewedAt)
	}
	if len(*calls) != 2 {
		t.Errorf("two pages expected, calls: %v", *calls)
	}
	if _, err := c.Items(ctx, conn, "not/an/id"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an id with slashes must be refused, got %v", err)
	}
}

func TestHTTPClient_ItemMediaAndChildren(t *testing.T) {
	srv, _ := fakeServer(t)
	c := NewHTTPClient("test")
	conn := Conn{URL: srv.URL, APIKey: key, UserID: uid}
	ctx := context.Background()

	it, err := c.Item(ctx, conn, film)
	if err != nil || len(it.Media) != 1 {
		t.Fatalf("item: %+v %v", it, err)
	}
	// Bitrate in kbit/s, the default audio stream, the video's resolution.
	if m := it.Media[0]; m != (Media{ID: film, Container: "mkv", Size: 9000000000, Bitrate: 9500, VideoCodec: "h264", AudioCodec: "ac3", AudioChannels: 6, VideoResolution: "1080"}) {
		t.Errorf("media: %+v", m)
	}
	if _, err := c.Item(ctx, conn, "99999999999999999999999999999999"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown item must be ErrNotFound, got %v", err)
	}

	kids, err := c.Children(ctx, conn, season)
	if err != nil || len(kids) != 2 {
		t.Fatalf("children (the trailer is not one): %+v %v", kids, err)
	}
	if kids[0].ID != ep1 || kids[1].ID != ep2 {
		t.Errorf("episodes come in order of their number: %s, %s", kids[0].Title, kids[1].Title)
	}
	e := kids[1]
	if e.SeriesTitle != "Dark" || e.SeasonTitle != "Staffel 1" || e.SeriesID != series || e.SeasonID != season || e.Index != 2 || e.ParentIndex != 1 {
		t.Errorf("episode fields: %+v", e)
	}
	if e.ThumbID != series || e.Watched() || e.ViewOffset != 600000 || e.Duration != 3100000 {
		t.Errorf("an episode shows its series' poster and its progress: %+v", e)
	}
}

func TestSeriesCountsEpisodes(t *testing.T) {
	var d dto
	if err := json.Unmarshal([]byte(seriesJSON), &d); err != nil {
		t.Fatal(err)
	}
	it, ok := d.item()
	if !ok || it.Type != TypeSeries || it.LeafCount != 6 || it.ViewedLeafCount != 3 || it.Watched() || it.ChildCount != 2 {
		t.Errorf("series: %+v", it)
	}
	d.UserData.UnplayedItemCount = new(int)
	if it, _ := d.item(); !it.Watched() {
		t.Errorf("no unplayed episode left means watched: %+v", it)
	}
}

func TestHTTPClient_ContinueDeduplicates(t *testing.T) {
	srv, _ := fakeServer(t)
	c := NewHTTPClient("test")
	got, err := c.Continue(context.Background(), Conn{URL: srv.URL, APIKey: key, UserID: uid})
	if err != nil || len(got) != 2 || got[0].ID != film || got[1].ID != ep1 {
		t.Fatalf("continue: %+v %v", got, err)
	}
}

func TestHTTPClient_WatchedScanImageOpenReport(t *testing.T) {
	srv, calls := fakeServer(t)
	c := NewHTTPClient("test")
	conn := Conn{URL: srv.URL + "/", APIKey: key, UserID: uid}
	ctx := context.Background()

	if err := c.SetWatched(ctx, conn, film, true); err != nil {
		t.Fatal(err)
	}
	if err := c.SetWatched(ctx, conn, film, false); err != nil {
		t.Fatal(err)
	}
	if err := c.Scan(ctx, conn); err != nil {
		t.Fatal(err)
	}
	want := []string{"POST /UserPlayedItems/" + film + "?userId=" + uid, "DELETE /UserPlayedItems/" + film + "?userId=" + uid, "POST /Library/Refresh"}
	for i, w := range want {
		if (*calls)[i] != w {
			t.Errorf("call %d = %q, want %q", i, (*calls)[i], w)
		}
	}

	b, ct, err := c.Image(ctx, conn, film, ImagePrimary, 300, 450)
	if err != nil || string(b) != "JPEGDATA" || ct != "image/jpeg" {
		t.Fatalf("image: %q %q %v", b, ct, err)
	}
	if _, _, err := c.Image(ctx, conn, film, "Banner", 1, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown picture kind must be refused, got %v", err)
	}
	if _, _, err := c.Image(ctx, conn, "../x", ImagePrimary, 1, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("a path-like id must be refused, got %v", err)
	}
	if _, _, err := c.Image(ctx, conn, film, ImageLogo, 300, 100); err != nil {
		t.Fatal(err)
	}
	if last := (*calls)[len(*calls)-1]; !strings.Contains(last, "format=Png") {
		t.Errorf("a logo keeps its transparency: %s", last)
	}

	resp, err := c.Open(ctx, conn, film, film, "bytes=100-")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(body) != "0123456789" || resp.Header.Get("Content-Range") != "bytes 100-109/110" {
		t.Errorf("stream: %d %q %v", resp.StatusCode, body, resp.Header)
	}
	if _, err := c.Open(ctx, conn, film, "x/y", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("a bad media source id must be refused, got %v", err)
	}

	ev := PlayEvent{ItemID: film, MediaSourceID: film, PlaySessionID: "s1", PositionMs: 90000}
	for _, st := range []string{StateStart, StateProgress, StateStopped} {
		if err := c.Report(ctx, conn, st, ev); err != nil {
			t.Errorf("report %s: %v", st, err)
		}
	}
	if err := c.Report(ctx, conn, "rewind", ev); err == nil {
		t.Error("an unknown state must fail")
	}
}

func TestReportBody(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&got)
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("content type %q", r.Header.Get("Content-Type"))
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c := NewHTTPClient("1.2.3")
	c.DeviceID = "box-1"
	conn := Conn{URL: srv.URL, APIKey: key, UserID: uid}
	if err := c.Report(context.Background(), conn, StateProgress, PlayEvent{ItemID: film, PlaySessionID: "s1", PositionMs: 1500, Paused: true}); err != nil {
		t.Fatal(err)
	}
	// 1500 ms are 15 million ticks; direct play, never a transcode.
	if got["PositionTicks"] != float64(15000000) || got["PlayMethod"] != "DirectPlay" || got["IsPaused"] != true || got["PlaySessionId"] != "s1" {
		t.Errorf("body: %v", got)
	}
	if _, has := got["MediaSourceId"]; has {
		t.Errorf("an empty media source is left out: %v", got)
	}
}

func TestAuthorizationHeader(t *testing.T) {
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		io.WriteString(w, `{"Id":"x","Version":"10.10.7"}`)
	}))
	defer srv.Close()
	c := NewHTTPClient("1.2.3")
	c.DeviceID = "box-1"
	if _, err := c.Server(context.Background(), Conn{URL: srv.URL, APIKey: key}); err != nil {
		t.Fatal(err)
	}
	want := `MediaBrowser Client="DreamHub", Device="DreamHub", DeviceId="box-1", Version="1.2.3", Token="` + key + `"`
	if auth != want {
		t.Errorf("Authorization = %q", auth)
	}
	auth = ""
	if _, err := c.PublicInfo(context.Background(), srv.URL); err != nil || auth != "" {
		t.Errorf("the public call sends no key, got %q (%v)", auth, err)
	}
}

func TestHTTPClient_Errors(t *testing.T) {
	ctx := context.Background()
	status := http.StatusOK
	body := `{}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	defer srv.Close()
	c := NewHTTPClient("t")
	conn := Conn{URL: srv.URL, APIKey: key, UserID: uid}

	cases := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"unauthorized", 401, "", ErrUnauthorized},
		{"forbidden", 403, "", ErrUnauthorized},
		{"proxy down 502", 502, "", ErrUnreachable},
		{"cloudflare 521", 521, "", ErrUnreachable},
		{"server error", 500, "", ErrNotJellyfinAnswer},
		{"html page", 200, "<html>NAS</html>", ErrNotJellyfinAnswer},
		{"other json", 200, `{"hello":"world"}`, ErrNotJellyfinAnswer},
	}
	for _, tc := range cases {
		status, body = tc.status, tc.body
		if _, err := c.Server(ctx, conn); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
		}
	}
	srv.Close()
	err := func() error { _, err := c.Server(ctx, conn); return err }()
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("a closed server is unreachable, got %v", err)
	}
	if strings.Contains(err.Error(), key) || strings.Contains(err.Error(), srv.URL) {
		t.Errorf("an error text must not carry the key or the request URL: %v", err)
	}
}

func TestHTTPClient_AnswerIsCapped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"Id":"x","Version":"`)
		chunk := strings.Repeat("a", 1<<20)
		for range 70 {
			io.WriteString(w, chunk)
		}
		io.WriteString(w, `"}`)
	}))
	defer srv.Close()
	_, err := NewHTTPClient("t").Server(context.Background(), Conn{URL: srv.URL, APIKey: key})
	if err == nil || !errors.Is(err, ErrNotJellyfinAnswer) {
		t.Fatalf("a 70 MB answer must be refused, got %v", err)
	}
}

func TestStreamHeaderTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release // a server that never answers
	}))
	defer srv.Close()
	defer close(release)
	defer func(d time.Duration) { streamHeaderTimeout = d }(streamHeaderTimeout)
	streamHeaderTimeout = 100 * time.Millisecond
	c := NewHTTPClient("t")
	start := time.Now()
	_, err := c.Open(context.Background(), Conn{URL: srv.URL, APIKey: key}, film, "", "")
	if !errors.Is(err, ErrUnreachable) || time.Since(start) > 5*time.Second {
		t.Fatalf("a stalled server must fail fast as unreachable: %v after %s", err, time.Since(start))
	}
}

func TestValidID(t *testing.T) {
	for id, want := range map[string]bool{
		film: true, "6f1c2d3e-4a5b-6c7d-8e9f-0a1b2c3d4e5f": true, "": false, "../etc": false,
		film + "/x": false, "abc": false, "12345": true, "1": true, "1234567890123456789": false, "12/3": false, "-1": false, strings.Repeat("g", 32): false, film + "?a=b": false,
	} {
		if ValidID(id) != want {
			t.Errorf("ValidID(%q) = %v", id, !want)
		}
	}
}

// J7 review: a redirect to another address would carry the key (Emby's
// X-Emby-Token is not dropped by Go across hosts) and make DreamHub call
// anything. It is refused; one on the server's own address is followed.
func TestRedirectsStayOnTheServer(t *testing.T) {
	for _, kind := range []string{ServerJellyfin, ServerEmby} {
		t.Run(kind, func(t *testing.T) {
			hits := 0
			other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits++
				io.WriteString(w, `{"Id":"x","Version":"10.10.7"}`)
			}))
			defer other.Close()
			target := strings.Replace(other.URL, "127.0.0.1", "localhost", 1) // another host name, same machine
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.HasSuffix(r.URL.Path, "/System/Info"):
					http.Redirect(w, r, target+"/System/Info", http.StatusFound)
				case strings.HasSuffix(r.URL.Path, "/Users"):
					http.Redirect(w, r, "/moved", http.StatusFound)
				default:
					io.WriteString(w, `[]`)
				}
			}))
			defer srv.Close()
			c := NewHTTPClient("1")
			conn := Conn{URL: srv.URL, APIKey: key, Kind: kind}
			if _, err := c.Server(context.Background(), conn); err == nil {
				t.Error("a redirect to another address must be refused")
			}
			if hits != 0 {
				t.Errorf("the other address was called %d times", hits)
			}
			if _, err := c.Users(context.Background(), conn); err != nil {
				t.Errorf("a redirect on the server's own address is followed: %v", err)
			}
		})
	}
}
