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
)

// Answers shaped like an Emby 4.8 server's, trimmed to what the client
// reads: numeric item ids, GUID users, no ProductName.
const (
	eFilm    = "1001"
	eSeries  = "2001"
	eSeason  = "3001"
	eEp1     = "4011"
	eLibM    = "5001"
	eLibS    = "5002"
	eViews   = `{"Items":[{"Id":"5001","Name":"Filme","CollectionType":"movies"},{"Id":"5002","Name":"Serien","CollectionType":"tvshows"}],"TotalRecordCount":2}`
	eFilmDto = `{"Name":"Das Boot","Id":"1001","Type":"Movie","ProductionYear":1981,"RunTimeTicks":89400000000,"ImageTags":{"Primary":"p"},
 "UserData":{"PlaybackPositionTicks":18000000000,"PlayCount":1,"Played":false}`
)

// embyServer answers like Emby: everything under /emby, the key in
// X-Emby-Token, PascalCase parameters and Emby's own paths. The film comes
// without MediaSources from /Items, as Emby's documented Fields do not
// name them, and with them from the single-item call.
func embyServer(t *testing.T, tolerateRoot bool) (*httptest.Server, *[]string) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if strings.Contains(r.URL.String(), key) {
			t.Errorf("the key is in the URL: %s", r.URL)
		}
		path, ok := strings.CutPrefix(r.URL.Path, "/emby")
		if !ok {
			if tolerateRoot && r.URL.Path == "/System/Info/Public" {
				http.NotFound(w, r) // Jellyfin's place: nothing there
				return
			}
			t.Errorf("Emby is called under /emby, got %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if path != "/System/Info/Public" {
			if r.Header.Get("X-Emby-Token") != key || r.Header.Get("Authorization") != "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
		}
		for k := range r.URL.Query() {
			if k[0] < 'A' || k[0] > 'Z' {
				t.Errorf("Emby's parameters are PascalCase, got %q in %s", k, r.URL.RawQuery)
			}
		}
		q := r.URL.Query()
		switch {
		case path == "/System/Info/Public":
			io.WriteString(w, `{"LocalAddress":"http://192.168.1.6:8096","ServerName":"Emby Box","Version":"4.8.11.0","OperatingSystem":"Linux","Id":"abc"}`)
		case path == "/System/Info":
			io.WriteString(w, `{"ServerName":"Emby Box","Version":"4.8.11.0","Id":"abc"}`)
		case path == "/Users":
			io.WriteString(w, `[{"Name":"alice","Id":"`+uid+`"}]`)
		case path == "/UserViews", path == "/UserItems/Resume", strings.HasPrefix(path, "/UserPlayedItems/"):
			t.Errorf("Jellyfin's path %s does not exist on Emby", path)
			http.NotFound(w, r)
		case path == "/Users/"+uid+"/Views":
			io.WriteString(w, eViews)
		case path == "/Items" && q.Get("ParentId") == eLibM:
			if q.Get("UserId") != uid || q.Get("IncludeItemTypes") != "Movie,Series" {
				t.Errorf("library query: %s", r.URL.RawQuery)
			}
			fmt.Fprintf(w, `{"Items":[%s}],"TotalRecordCount":1}`, eFilmDto)
		case path == "/Items" && q.Get("Ids") == eFilm:
			fmt.Fprintf(w, `{"Items":[%s}],"TotalRecordCount":1}`, eFilmDto)
		case path == "/Users/"+uid+"/Items/"+eFilm:
			io.WriteString(w, strings.TrimSuffix(eFilmDto, `}`)+`},"MediaSources":[{"Id":"mediasource_1001","Container":"mkv","Size":5,"Bitrate":8000000,
 "MediaStreams":[{"Type":"Video","Codec":"h264","Height":1080}]}]}`)
		case path == "/Items" && q.Get("ParentId") == eSeason:
			fmt.Fprintf(w, `{"Items":[{"Name":"Anfang","Id":"%s","Type":"Episode","IndexNumber":1,"ParentIndexNumber":1,"SeriesId":"%s"}],"TotalRecordCount":1}`, eEp1, eSeries)
		case path == "/Users/"+uid+"/Items/Resume":
			fmt.Fprintf(w, `{"Items":[%s}],"TotalRecordCount":1}`, eFilmDto)
		case path == "/Shows/NextUp":
			if q.Get("UserId") != uid {
				t.Errorf("next up without the user: %s", r.URL.RawQuery)
			}
			fmt.Fprintf(w, `{"Items":[{"Name":"Anfang","Id":"%s","Type":"Episode"}],"TotalRecordCount":1}`, eEp1)
		case strings.HasPrefix(path, "/Users/"+uid+"/PlayedItems/"):
			w.WriteHeader(http.StatusOK)
			io.WriteString(w, `{"Played":true}`)
		case path == "/Library/Refresh":
			w.WriteHeader(http.StatusNoContent)
		case path == "/Items/"+eFilm+"/Images/Logo":
			if q.Get("Format") != "png" {
				t.Errorf("Emby lists its formats in lower case: %s", r.URL.RawQuery)
			}
			w.Header().Set("Content-Type", "image/png")
			io.WriteString(w, "PNGDATA")
		case path == "/Videos/"+eFilm+"/stream":
			if q.Get("Static") != "true" || q.Has("MediaSourceId") || q.Has("mediaSourceId") {
				t.Errorf("the original file without a media source (Emby documents none): %s", r.URL.RawQuery)
			}
			w.WriteHeader(http.StatusPartialContent)
			io.WriteString(w, "0123456789")
		case strings.HasPrefix(path, "/Sessions/Playing"):
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if body["ItemId"] != eFilm || body["PlayMethod"] == "" && path != "/Sessions/Playing/Stopped" {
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

func TestEmby_Calls(t *testing.T) {
	srv, calls := embyServer(t, false)
	c := NewHTTPClient("test")
	conn := Conn{URL: srv.URL, APIKey: key, UserID: uid, Kind: ServerEmby}
	ctx := context.Background()

	if info, err := c.Server(ctx, conn); err != nil || info.Kind != ServerEmby || info.Name != "Emby Box" {
		t.Fatalf("server: %+v %v", info, err)
	}
	if _, err := c.Server(ctx, Conn{URL: srv.URL, APIKey: "wrong", Kind: ServerEmby}); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("a wrong key: %v", err)
	}
	if users, err := c.Users(ctx, conn); err != nil || len(users) != 1 {
		t.Fatalf("users: %+v %v", users, err)
	}
	libs, err := c.Libraries(ctx, conn)
	if err != nil || len(libs) != 2 || libs[0] != (Library{ID: eLibM, Title: "Filme", Kind: KindMovies}) {
		t.Fatalf("libraries (Emby's Users/{id}/Views): %+v %v", libs, err)
	}
	items, err := c.Items(ctx, conn, eLibM)
	if err != nil || len(items) != 1 || items[0].ID != eFilm || items[0].Duration != 8940000 || items[0].ViewOffset != 1800000 {
		t.Fatalf("items: %+v %v", items, err)
	}
	it, err := c.Item(ctx, conn, eFilm)
	if err != nil || len(it.Media) != 1 || it.Media[0].ID != "mediasource_1001" || it.Media[0].VideoResolution != "1080" || it.Media[0].Bitrate != 8000 {
		t.Fatalf("item falls back to the single-item call for its media sources: %+v %v", it, err)
	}
	kids, err := c.Children(ctx, conn, eSeason)
	if err != nil || len(kids) != 1 || kids[0].ID != eEp1 {
		t.Fatalf("children: %+v %v", kids, err)
	}
	cont, err := c.Continue(ctx, conn)
	if err != nil || len(cont) != 2 || cont[0].ID != eFilm || cont[1].ID != eEp1 {
		t.Fatalf("continue: %+v %v", cont, err)
	}
	if err := c.SetWatched(ctx, conn, eFilm, true); err != nil {
		t.Fatal(err)
	}
	if err := c.SetWatched(ctx, conn, eFilm, false); err != nil {
		t.Fatal(err)
	}
	if err := c.Scan(ctx, conn); err != nil {
		t.Fatal(err)
	}
	got := *calls
	for _, w := range []string{"POST /emby/Users/" + uid + "/PlayedItems/" + eFilm, "DELETE /emby/Users/" + uid + "/PlayedItems/" + eFilm, "POST /emby/Library/Refresh"} {
		found := false
		for _, g := range got {
			found = found || g == w
		}
		if !found {
			t.Errorf("missing call %q in %v", w, got)
		}
	}
	if _, _, err := c.Image(ctx, conn, eFilm, ImageLogo, 300, 100); err != nil {
		t.Fatal(err)
	}
	resp, err := c.Open(ctx, conn, eFilm, "mediasource_1001", "bytes=0-")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "0123456789" {
		t.Errorf("stream: %q", b)
	}
	for _, st := range []string{StateStart, StateProgress, StateStopped} {
		if err := c.Report(ctx, conn, st, PlayEvent{ItemID: eFilm, MediaSourceID: "mediasource_1001", PlaySessionID: "s", PositionMs: 5}); err != nil {
			t.Errorf("report %s: %v", st, err)
		}
	}
}

func TestEmby_AddressWithEmbySuffixIsNotDoubled(t *testing.T) {
	srv, calls := embyServer(t, false)
	c := NewHTTPClient("test")
	if _, err := c.Server(context.Background(), Conn{URL: srv.URL + "/emby/", APIKey: key, Kind: ServerEmby}); err != nil {
		t.Fatal(err)
	}
	if (*calls)[0] != "GET /emby/System/Info" {
		t.Errorf("call %q", (*calls)[0])
	}
}

func TestPublicInfoDetectsTheDialect(t *testing.T) {
	c := NewHTTPClient("test")
	// Jellyfin: answers at the root with a product name.
	jf, _ := fakeServer(t)
	if info, err := c.PublicInfo(context.Background(), jf.URL); err != nil || info.Kind != ServerJellyfin {
		t.Fatalf("jellyfin: %+v %v", info, err)
	}
	// Emby: nothing at the root, no product name under /emby.
	em, calls := embyServer(t, true)
	info, err := c.PublicInfo(context.Background(), em.URL)
	if err != nil || info.Kind != ServerEmby || info.Name != "Emby Box" || info.Product != "" {
		t.Fatalf("emby: %+v %v (calls %v)", info, err, *calls)
	}
	// Something else at the address: the first error, not Emby's.
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	if _, err := c.PublicInfo(context.Background(), other.URL); !errors.Is(err, ErrNotFound) {
		t.Errorf("nothing there: %v", err)
	}
}

func TestDetectKind(t *testing.T) {
	for in, want := range map[string]string{
		"Jellyfin Server": ServerJellyfin, "jellyfin": ServerJellyfin, "Emby Server": ServerEmby, "": ServerEmby, "Something": ServerJellyfin,
	} {
		if got := DetectKind(in); got != want {
			t.Errorf("DetectKind(%q) = %s, want %s", in, got, want)
		}
	}
	for in, want := range map[string]string{"": ServerJellyfin, "emby": ServerEmby, " EMBY ": ServerEmby, "plex": ServerJellyfin, "jellyfin": ServerJellyfin} {
		if got := NormalizeKind(in); got != want {
			t.Errorf("NormalizeKind(%q) = %s", in, got)
		}
	}
}

func TestIDTag(t *testing.T) {
	for _, tc := range []struct{ kind, prov, id, want string }{
		{ServerJellyfin, "tmdb", "123", "[tmdbid-123]"},
		{"", "imdb", "tt0082096", "[imdbid-tt0082096]"},
		{ServerEmby, "tmdb", "123", "[tmdbid=123]"},
		{ServerEmby, "tvdb", "95491", "[tvdbid=95491]"},
		{ServerEmby, "anidb", "1", ""},
	} {
		if got := IDTag(tc.kind, tc.prov, tc.id); got != tc.want {
			t.Errorf("IDTag(%q,%q,%q) = %q, want %q", tc.kind, tc.prov, tc.id, got, tc.want)
		}
	}
}

// A Jellyfin connection never uses Emby's header or paths.
func TestJellyfinDialectIsUnchanged(t *testing.T) {
	var path, auth, emby string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth, emby = r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("X-Emby-Token")
		io.WriteString(w, `{"Id":"x","Version":"10.10.7"}`)
	}))
	defer srv.Close()
	for _, kind := range []string{"", ServerJellyfin, "nonsense"} {
		if _, err := NewHTTPClient("t").Server(context.Background(), Conn{URL: srv.URL, APIKey: key, Kind: kind}); err != nil {
			t.Fatal(err)
		}
		if path != "/System/Info" || emby != "" || !strings.HasPrefix(auth, "MediaBrowser ") {
			t.Errorf("kind %q: path %q auth %q emby %q", kind, path, auth, emby)
		}
	}
}
