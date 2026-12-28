package tmdb

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
)

func TestSearchAndEpisode_BothKeyForms(t *testing.T) {
	var gotKey, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotAuth = r.URL.Query().Get("api_key"), r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/search/multi":
			w.Write([]byte(`{"results":[{"media_type":"movie","id":949,"title":"Heat","release_date":"1995-12-15","overview":" Ein Cop jagt einen Profi. ","vote_average":7.9,"vote_count":7000,"genre_ids":[80,18],"poster_path":"/umSVjVdbVwtx5ryCA2QXL44Durm.jpg"},{"media_type":"person","id":1,"name":"Al Pacino"},{"media_type":"tv","id":7,"name":"Heat","first_air_date":""}]}`))
		case "/tv/7/season/1/episode/2":
			w.Write([]byte(`{"name":"Pilot, Teil 2"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &HTTPClient{HTTP: srv.Client(), BaseURL: srv.URL}

	res, err := c.Search(context.Background(), "v3key", "Heat", "de-DE")
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 || res[0].Kind != "movie" || res[0].ID != 949 || res[0].Title != "Heat" || res[0].Year != 1995 || res[1].Kind != "tv" {
		t.Errorf("unexpected results (people must be skipped): %+v", res)
	}
	if res[0].Overview != "Ein Cop jagt einen Profi." || res[0].Rating != 7.9 || res[0].Votes != 7000 ||
		len(res[0].GenreIDs) != 2 || res[0].PosterPath != "/umSVjVdbVwtx5ryCA2QXL44Durm.jpg" {
		t.Errorf("enrichment details not read: %+v", res[0])
	}
	if gotKey != "v3key" || gotAuth != "" {
		t.Errorf("a v3 key goes in the query, got key=%q auth=%q", gotKey, gotAuth)
	}

	name, err := c.EpisodeTitle(context.Background(), "eyJhbGciOi.token", 7, 1, 2, "de-DE")
	if err != nil || name != "Pilot, Teil 2" {
		t.Fatalf("episode: %q, %v", name, err)
	}
	if gotKey != "" || gotAuth != "Bearer eyJhbGciOi.token" {
		t.Errorf("a v4 token goes in the Authorization header, got key=%q auth=%q", gotKey, gotAuth)
	}
	if name, err := c.EpisodeTitle(context.Background(), "k", 7, 9, 9, "de-DE"); err != nil || name != "" {
		t.Errorf("an unknown episode is no title, not an error: %q, %v", name, err)
	}
	if _, err := c.Search(context.Background(), "", "x", "de-DE"); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("no key: want ErrNotConfigured, got %v", err)
	}
}

func TestImage_OnlyFetchesTMDBImagePaths(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte("jpegbytes"))
	}))
	defer srv.Close()
	c := &HTTPClient{HTTP: srv.Client(), ImageBaseURL: srv.URL}

	b, ct, err := c.Image(context.Background(), "w185", "/abc123.jpg")
	if err != nil || string(b) != "jpegbytes" || ct != "image/jpeg" || gotPath != "/w185/abc123.jpg" {
		t.Fatalf("got %q %q %v from %q", b, ct, err, gotPath)
	}
	for _, bad := range [][2]string{{"original", "/abc.jpg"}, {"w185", "/../etc/passwd"}, {"w185", "//evil.com/x.jpg"}, {"w185", "/a.svg"}, {"w185", "abc.jpg"}} {
		if _, _, err := c.Image(context.Background(), bad[0], bad[1]); !errors.Is(err, ErrInvalidImage) {
			t.Errorf("%v: want ErrInvalidImage, got %v", bad, err)
		}
	}
}

func TestErrors_NeverCarryTheKey(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close() // nothing listens: the call fails with a *url.Error
	c := &HTTPClient{HTTP: http.DefaultClient, BaseURL: srv.URL}
	_, err := c.Search(context.Background(), "SECRETKEY", "Heat", "de-DE")
	if err == nil || strings.Contains(err.Error(), "SECRETKEY") {
		t.Fatalf("the error must not hold the key: %v", err)
	}
}

func TestEpisodes_SeasonListWithoutSpecials(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/tv/7":
			w.Write([]byte(`{"seasons":[{"season_number":0},{"season_number":1},{"season_number":2}]}`))
		case "/tv/7/season/1":
			w.Write([]byte(`{"episodes":[{"id":11,"episode_number":1,"name":" Pilot ","air_date":"2020-01-02","overview":" Der Anfang. "},{"episode_number":2,"name":"Zwei","air_date":""}]}`))
		case "/tv/7/season/2":
			w.Write([]byte(`{"episodes":[{"episode_number":1,"name":"Neu","air_date":"2021-03-04"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &HTTPClient{HTTP: srv.Client(), BaseURL: srv.URL}
	eps, err := c.Episodes(context.Background(), "k", 7, "de-DE")
	if err != nil || len(eps) != 3 || eps[0] != (Episode{Season: 1, Number: 1, Name: "Pilot", AirDate: "2020-01-02", ID: 11, Overview: "Der Anfang."}) || eps[2] != (Episode{Season: 2, Number: 1, Name: "Neu", AirDate: "2021-03-04"}) {
		t.Fatalf("episodes: %+v, %v", eps, err)
	}
	if strings.Join(paths, " ") != "/tv/7 /tv/7/season/1 /tv/7/season/2" {
		t.Errorf("season 0 must not be asked for: %v", paths)
	}
	if _, err := c.Episodes(context.Background(), "k", 8, "de-DE"); err == nil {
		t.Error("an unknown series is an error here (the caller treats it as no list)")
	}
}

// R3-7-07: an answer far larger than any real one is refused, not read
// into memory.
func TestSearch_RefusesAnOversizedAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"results":[{"title":"`))
		chunk := []byte(strings.Repeat("x", 1<<16))
		for i := 0; i < (maxAnswerBytes>>16)+2; i++ {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
		w.Write([]byte(`"}]}`))
	}))
	defer srv.Close()
	c := &HTTPClient{HTTP: srv.Client(), BaseURL: srv.URL}
	if _, err := c.Search(context.Background(), "v3key", "Heat", "de-DE"); !errors.Is(err, httpx.ErrAnswerTooLarge) {
		t.Fatalf("an oversized answer must be refused as too large, got %v", err)
	}
}
