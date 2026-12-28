package api_test

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type tvPhotosAnswer struct {
	V        int
	OK       bool
	Code     string
	Age      int64
	Interval int64
	ID, Name string
	Count    int
	Next     string
	Items    []struct {
		ID, Name, Cover, Title, URL string
		Count                       int
	}
}

// The photo page: not in the menu until Immich is set up and the plugin
// knows the slideshow block; the albums and one album's pictures come from
// the server, the picture is served by the backend, and while Immich is down
// the last known albums stay (ok false, a code).
func TestTV_Photos(t *testing.T) {
	up := true
	var pics strings.Builder
	for i := 0; i < 55; i++ {
		if i > 0 {
			pics.WriteString(",")
		}
		pics.WriteString(`{"id":"cccccccc-` + string(rune('a'+i/26)) + string(rune('a'+i%26)) + `","type":"IMAGE","fileCreatedAt":"2024-07-01T10:00:00.000Z"}`)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		if r.Header.Get("x-api-key") != "k-123" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/api/albums":
			_, _ = w.Write([]byte(`[{"id":"aaaaaaaa-0000","albumName":"Holiday","assetCount":55,"albumThumbnailAssetId":"cccccccc-aa"}]`))
		case r.URL.Path == "/api/albums/aaaaaaaa-0000":
			_, _ = w.Write([]byte(`{"id":"aaaaaaaa-0000","albumName":"Holiday","assets":[` + pics.String() + `]}`))
		case strings.HasSuffix(r.URL.Path, "/thumbnail"):
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("JPEG"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	e := newEnv(t)
	withSlides := tvHandshake + ",slideshow"
	has := func(hs string) bool {
		var pages tvPagesAnswer
		e.json(t, "GET", "/api/v1/tv/pages", "", withTV(hs), 200, &pages)
		for _, p := range pages.Pages {
			if p.ID == "photos" {
				if p.Block != "slideshow" || p.Source != "/api/v1/tv/photos" {
					t.Errorf("page: %+v", p)
				}
				return true
			}
		}
		return false
	}
	if has(withSlides) {
		t.Fatal("no photo page without a photo server")
	}
	var a tvPhotosAnswer
	e.json(t, "GET", "/api/v1/tv/photos", "", nil, 200, &a)
	if a.OK || a.Code != "unconfigured" || len(a.Items) != 0 {
		t.Fatalf("unconfigured: %+v", a)
	}

	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"immich.url":"`+srv.URL+`","immich.apiKey":"k-123","immich.slideshowSeconds":12}}`, nil)
	if has(tvHandshake) || !has(withSlides) {
		t.Fatal("the photo page needs the slideshow block, and only then it is offered")
	}
	e.json(t, "GET", "/api/v1/tv/photos", "", nil, 200, &a)
	if !a.OK || a.V != 1 || a.Interval != 12 || len(a.Items) != 1 || a.Items[0].Name != "Holiday" || a.Items[0].Count != 55 ||
		a.Items[0].Cover != "/api/v1/tv/photos/asset/cccccccc-aa?size=thumbnail" {
		t.Fatalf("albums: %+v", a)
	}
	// The settings page chooses from every album; the choice narrows what the TV lists.
	var choice struct {
		Configured, OK bool
		Albums         []struct {
			ID, Name string
			Count    int
			Selected bool
		}
	}
	e.json(t, "GET", "/api/v1/tv/photo-albums", "", nil, 200, &choice)
	if !choice.Configured || !choice.OK || len(choice.Albums) != 1 || !choice.Albums[0].Selected {
		t.Fatalf("the choice: %+v", choice)
	}
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"immich.albums":"none"}}`, nil)
	e.json(t, "GET", "/api/v1/tv/photos", "", nil, 200, &a)
	if len(a.Items) != 0 {
		t.Fatalf("no album chosen: %+v", a)
	}
	e.json(t, "GET", "/api/v1/tv/photo-albums", "", nil, 200, &choice)
	if len(choice.Albums) != 1 || choice.Albums[0].Selected {
		t.Fatalf("the choice after none: %+v", choice)
	}
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"immich.albums":"aaaaaaaa-0000"}}`, nil)
	e.json(t, "GET", "/api/v1/tv/photos", "", nil, 200, &a)
	if len(a.Items) != 1 {
		t.Fatalf("the album chosen: %+v", a)
	}
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"immich.albums":""}}`, nil)
	var p1, p2 tvPhotosAnswer
	e.json(t, "GET", "/api/v1/tv/photos/aaaaaaaa-0000", "", nil, 200, &p1)
	if !p1.OK || p1.Name != "Holiday" || p1.Count != 55 || len(p1.Items) != 50 || p1.Next != "50" ||
		p1.Items[0].URL != "/api/v1/tv/photos/asset/cccccccc-aa?size=preview" {
		t.Fatalf("page 1: %+v", p1)
	}
	e.json(t, "GET", "/api/v1/tv/photos/aaaaaaaa-0000?after=50", "", nil, 200, &p2)
	if len(p2.Items) != 5 || p2.Next != "" || !p2.OK {
		t.Fatalf("page 2: %+v", p2)
	}
	var er struct{ Error struct{ Code string } }
	e.json(t, "GET", "/api/v1/tv/photos/not..valid", "", nil, 404, &er)
	if er.Error.Code != "tv_photo_unknown" {
		t.Errorf("bad id: %+v", er)
	}
	resp, body := e.do(t, "GET", "/api/v1/tv/photos/asset/cccccccc-aa?size=preview", "", nil)
	if resp.StatusCode != 200 || string(body) != "JPEG" || resp.Header.Get("Content-Type") != "image/jpeg" {
		t.Errorf("picture: %d %q %q", resp.StatusCode, body, resp.Header.Get("Content-Type"))
	}

	// Immich goes off: the last albums and album stay, with a code.
	up = false
	e.json(t, "GET", "/api/v1/tv/photos", "", nil, 200, &a)
	if a.OK || a.Code != "offline" || len(a.Items) != 1 {
		t.Errorf("offline albums: %+v", a)
	}
	e.json(t, "GET", "/api/v1/tv/photos/aaaaaaaa-0000", "", nil, 200, &p1)
	if p1.OK || p1.Code != "offline" || len(p1.Items) != 50 {
		t.Errorf("offline album: %+v", p1)
	}
	resp, _ = e.do(t, "GET", "/api/v1/tv/photos/asset/cccccccc-aa", "", nil)
	if resp.StatusCode != 502 {
		t.Errorf("offline picture: %d", resp.StatusCode)
	}
	// A wrong key is told apart.
	up = true
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"immich.apiKey":"nope"}}`, nil)
	e.json(t, "GET", "/api/v1/tv/photos", "", nil, 200, &a)
	if a.OK || a.Code != "key" {
		t.Errorf("wrong key: %+v", a)
	}
}

// The album's cover for the side panel: one small square JPEG made from the server's preview picture
// (the box cannot decode the server's WebP thumbnails and must not decode a 1440 px picture for a
// 210 px corner). It is kept, so the list scrolls without asking the server again.
func TestTV_PhotoCover(t *testing.T) {
	up := true
	asked := 0
	var preview bytes.Buffer
	src := image.NewRGBA(image.Rect(0, 0, 600, 400))
	for x := 0; x < 600; x++ {
		for y := 0; y < 400; y++ {
			src.Set(x, y, color.RGBA{uint8(x / 3), uint8(y / 2), 90, 255})
		}
	}
	if err := jpeg.Encode(&preview, src, nil); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		switch {
		case r.URL.Path == "/api/albums":
			_, _ = w.Write([]byte(`[{"id":"aaaaaaaa-0000","albumName":"Holiday","assetCount":55,"albumThumbnailAssetId":"cccccccc-aa"},{"id":"aaaaaaaa-0001","albumName":"Empty","assetCount":0}]`))
		case r.URL.Path == "/api/assets/cccccccc-aa/thumbnail" && r.URL.Query().Get("size") == "preview":
			asked++
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(preview.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	e := newEnv(t)
	var er struct{ Error struct{ Code string } }
	e.json(t, "GET", "/api/v1/tv/photo-cover/aaaaaaaa-0000", "", nil, 404, &er)
	if er.Error.Code != "tv_photo_unknown" {
		t.Errorf("no photo server: %+v", er)
	}
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"immich.url":"`+srv.URL+`","immich.apiKey":"k-123"}}`, nil)
	resp, body := e.do(t, "GET", "/api/v1/tv/photo-cover/aaaaaaaa-0000", "", nil)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("cover: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	img, err := jpeg.Decode(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("not a JPEG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 420 || b.Dy() != 420 {
		t.Errorf("size %v, want 420 x 420", b)
	}
	if len(body) > 60000 {
		t.Errorf("a cover of %d bytes is too much for a corner", len(body))
	}
	_, body2 := e.do(t, "GET", "/api/v1/tv/photo-cover/aaaaaaaa-0000", "", nil)
	if asked != 1 || !bytes.Equal(body, body2) {
		t.Errorf("the second ask reads the server again (%d reads)", asked)
	}
	// the server goes off: a kept cover is still served; an unknown width is clamped, a new width is made again
	up = false
	resp, _ = e.do(t, "GET", "/api/v1/tv/photo-cover/aaaaaaaa-0000", "", nil)
	if resp.StatusCode != 200 {
		t.Errorf("kept cover offline: %d", resp.StatusCode)
	}
	resp, _ = e.do(t, "GET", "/api/v1/tv/photo-cover/aaaaaaaa-0000?w=240", "", nil)
	if resp.StatusCode != 502 {
		t.Errorf("a new width needs the server: %d", resp.StatusCode)
	}
	up = true
	_, small := e.do(t, "GET", "/api/v1/tv/photo-cover/aaaaaaaa-0000?w=240", "", nil)
	if img, err := jpeg.Decode(bytes.NewReader(small)); err != nil || img.Bounds().Dx() != 240 {
		t.Errorf("w=240: %v", err)
	}
	_, huge := e.do(t, "GET", "/api/v1/tv/photo-cover/aaaaaaaa-0000?w=99999", "", nil)
	if img, err := jpeg.Decode(bytes.NewReader(huge)); err != nil || img.Bounds().Dx() != 720 {
		t.Errorf("w=99999 is clamped to 720: %v", err)
	}
	// an album without a picture, an unknown album and a bad id
	e.json(t, "GET", "/api/v1/tv/photo-cover/aaaaaaaa-0001", "", nil, 404, &er)
	if er.Error.Code != "tv_photo_unknown" {
		t.Errorf("no cover: %+v", er)
	}
	e.json(t, "GET", "/api/v1/tv/photo-cover/bbbbbbbb-0000", "", nil, 404, &er)
	e.json(t, "GET", "/api/v1/tv/photo-cover/not..valid", "", nil, 404, &er)
}

// The Photos timeline: single pictures newest first, paged, read from the albums the settings chose (every
// album when none is chosen) and only with the explicit "library" scope from the whole server.
func TestTV_PhotoTimeline(t *testing.T) {
	var gotBody []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/albums":
			_, _ = w.Write([]byte(`[{"id":"aaaaaaaa-0000","albumName":"Holiday","assetCount":2},{"id":"aaaaaaaa-0001","albumName":"Home","assetCount":1}]`))
		case r.URL.Path == "/api/search/metadata":
			var buf bytes.Buffer
			_, _ = buf.ReadFrom(r.Body)
			mu.Lock()
			gotBody = append(gotBody, buf.String())
			mu.Unlock()
			if strings.Count(buf.String(), "aaaaaaaa-") > 1 {
				_, _ = w.Write([]byte(`{"assets":{"items":[],"nextPage":null}}`)) // Immich: a picture in all the albums named
				return
			}
			_, _ = w.Write([]byte(`{"assets":{"items":[{"id":"cccccccc-aa","type":"IMAGE","fileCreatedAt":"2024-07-02T10:00:00.000Z"},{"id":"cccccccc-ab","type":"VIDEO","fileCreatedAt":"2024-07-02T09:00:00.000Z"},{"id":"cccccccc-ac","type":"IMAGE","isArchived":true,"fileCreatedAt":"2024-07-01T09:00:00.000Z"}],"nextPage":null}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	e := newEnv(t)
	var a struct {
		OK    bool
		Code  string
		Scope string
		Next  string
		Items []struct {
			ID, URL string
			Taken   int64
		}
	}
	e.json(t, "GET", "/api/v1/tv/photos/timeline", "", nil, 200, &a)
	if a.OK || a.Code != "unconfigured" {
		t.Fatalf("unconfigured: %+v", a)
	}
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"immich.url":"`+srv.URL+`","immich.apiKey":"k-123"}}`, nil)
	e.json(t, "GET", "/api/v1/tv/photos/timeline", "", nil, 200, &a)
	if !a.OK || a.Scope != "albums" || len(a.Items) != 1 || a.Items[0].ID != "cccccccc-aa" || a.Next != "" ||
		a.Items[0].URL != "/api/v1/tv/photos/asset/cccccccc-aa?size=preview" || a.Items[0].Taken == 0 {
		t.Fatalf("page 1 (videos and archived pictures left out, a picture in two albums once): %+v", a)
	}
	if len(gotBody) != 2 || strings.Contains(gotBody[0]+gotBody[1], `"aaaaaaaa-0000","aaaaaaaa-0001"`) ||
		!strings.Contains(gotBody[0]+gotBody[1], `"albumIds":["aaaaaaaa-0000"]`) || !strings.Contains(gotBody[0]+gotBody[1], `"albumIds":["aaaaaaaa-0001"]`) ||
		!strings.Contains(gotBody[0], `"order":"desc"`) {
		t.Errorf("albums scope asks every album on its own, newest first: %v", gotBody)
	}
	e.json(t, "GET", "/api/v1/tv/photos/timeline?after=1720000000", "", nil, 200, &a)
	if !strings.Contains(gotBody[2], `"takenBefore":"2024-07-03T09:46:40.000Z"`) {
		t.Errorf("the cursor is the day the page before ended on: %s", gotBody[2])
	}
	// a chosen album narrows it; none chosen is no picture and no ask
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"immich.albums":"aaaaaaaa-0001"}}`, nil)
	e.json(t, "GET", "/api/v1/tv/photos/timeline", "", nil, 200, &a)
	if !strings.Contains(gotBody[len(gotBody)-1], `"albumIds":["aaaaaaaa-0001"]`) {
		t.Errorf("chosen album: %s", gotBody[len(gotBody)-1])
	}
	n := len(gotBody)
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"immich.albums":"none"}}`, nil)
	e.json(t, "GET", "/api/v1/tv/photos/timeline", "", nil, 200, &a)
	if !a.OK || len(a.Items) != 0 || len(gotBody) != n {
		t.Errorf("none chosen: %+v", a)
	}
	// the whole library only when the setting says so
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"immich.scope":"library"}}`, nil)
	e.json(t, "GET", "/api/v1/tv/photos/timeline", "", nil, 200, &a)
	if a.Scope != "library" || len(a.Items) != 1 || strings.Contains(gotBody[len(gotBody)-1], "albumIds") {
		t.Errorf("library scope: %+v %s", a, gotBody[len(gotBody)-1])
	}
	resp, _ := e.do(t, "PATCH", "/api/v1/settings", `{"values":{"immich.scope":"everything"}}`, nil)
	if resp.StatusCode < 400 {
		t.Errorf("an unknown scope is refused: %d", resp.StatusCode)
	}
}
