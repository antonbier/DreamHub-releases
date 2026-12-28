package hubs

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/enrich"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// coverBoxes is a box whose recordings may have a cover file next to them.
type coverBoxes struct {
	*fakeBoxes
	mu    sync.Mutex
	files map[string][]byte // recording path -> the cover file's bytes
	vers  map[string]string
	looks int
}

func (c *coverBoxes) HasLocalCover(_ context.Context, p string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.looks++
	_, ok := c.files[p]
	return ok
}

func (c *coverBoxes) LocalCoverPaths(_ context.Context, ps []string) map[string]bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]bool{}
	for _, p := range ps {
		if _, ok := c.files[p]; ok {
			out[p] = true
		}
	}
	return out
}

func (c *coverBoxes) LocalCover(_ context.Context, p string) ([]byte, string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.files[p]
	return b, c.vers[p], ok
}

func jpegOf(w, h int, col color.Color) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, col)
		}
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, nil)
	return b.Bytes()
}

// S1: a film of the box with a cover file of its own advertises its picture and serves it cropped to a
// poster's shape, without a key and without a request to the outside.
func TestTVLibraryUsesTheCoverFileNextToARecording(t *testing.T) {
	ctx := box.With(context.Background(), "main")
	fb := &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": {
		rec("Fabled", "Drama, USA 2011", 5),
		rec("Zwei Kopien", "Komödie, DEU 2015", 6),
		rec("Eine Serie", "Staffel 2, Folge 3: Der Fall", 30),
		rec("Ohne Bild", "Krimi, DEU 2019", 7),
	}}}
	second := rec("Zwei Kopien", "Komödie, DEU 2015", 8)
	second.Path = "/media/hdd/movie/Zwei Kopien (2).ts"
	fb.recs["main"] = append(fb.recs["main"], second)
	e := newBoxEnv(t, fb)
	cb := &coverBoxes{fakeBoxes: fb, files: map[string][]byte{
		"/media/hdd/movie/Fabled.ts":     jpegOf(600, 400, color.RGBA{200, 30, 30, 255}), // a landscape picture: cropped to a poster
		"/media/hdd/movie/Zwei Kopien.ts": jpegOf(300, 450, color.RGBA{30, 200, 30, 255}),
		"/media/hdd/movie/Eine Serie.ts":  jpegOf(300, 450, color.RGBA{30, 30, 200, 255}),
	}, vers: map[string]string{"/media/hdd/movie/Fabled.ts": "v1"}}
	e.hub.Recordings = cb
	e.hub.Images = &enrich.ImageCache{Dir: t.TempDir(), MaxBytes: enrich.DefaultImageCacheBytes}
	user, _ := e.st.EnsureDefaultUser(ctx)

	call := func(h http.HandlerFunc, path string, set map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil).WithContext(httpx.WithUser(ctx, user))
		for k, v := range set {
			r.SetPathValue(k, v)
		}
		rec := httptest.NewRecorder()
		h(rec, r)
		return rec
	}
	cards := map[string]tvCard{}
	for _, id := range []string{"films", "series"} {
		rec := call(e.hub.tvRow, "/x", map[string]string{"id": id})
		var out struct {
			Items []tvCard `json:"items"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		for _, c := range out.Items {
			cards[c.T] = c
		}
	}
	if c := cards["Fabled"]; c.I != c.K || c.K == "" {
		t.Fatalf("a film with a cover file advertises its picture: %+v", c)
	}
	if c := cards["Ohne Bild"]; c.I != "" {
		t.Errorf("a film without a cover file has none: %+v", c)
	}
	if c := cards["Zwei Kopien"]; c.I != "" {
		t.Errorf("an entry of two recordings is not decided by one cover file: %+v", c)
	}
	if c := cards["Eine Serie"]; c.I != "" {
		t.Errorf("a series is not covered by a recording's file: %+v", c)
	}

	// The picture: 240 x 360, from the cover file, a JPEG.
	pic := func(card tvCard, w string) (*httptest.ResponseRecorder, image.Config) {
		r := httptest.NewRequest("GET", "/x?w="+w+"&fit=cover&k="+card.K, nil).WithContext(httpx.WithUser(ctx, user))
		rec := httptest.NewRecorder()
		e.hub.image(rec, r)
		cfg, _, _ := image.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
		return rec, cfg
	}
	rec1, cfg := pic(cards["Fabled"], "240")
	if rec1.Code != 200 || !strings.HasPrefix(rec1.Header().Get("Content-Type"), "image/jpeg") || cfg.Width != 240 || cfg.Height != 360 {
		t.Fatalf("picture: %d %s %dx%d", rec1.Code, rec1.Header().Get("Content-Type"), cfg.Width, cfg.Height)
	}
	if _, cfg := pic(cards["Fabled"], "120"); cfg.Width != 120 || cfg.Height != 180 {
		t.Errorf("small size: %dx%d", cfg.Width, cfg.Height)
	}
	// A picture of an entry without a cover file does not come from here (no poster either: not found).
	if rec, _ := pic(cards["Ohne Bild"], "240"); rec.Code == 200 {
		t.Errorf("no cover file, no picture: %d", rec.Code)
	}
	// The cover file is replaced: another version, another picture (the cache does not hold the old one).
	cb.mu.Lock()
	cb.files["/media/hdd/movie/Fabled.ts"] = jpegOf(600, 400, color.RGBA{10, 10, 10, 255})
	cb.vers["/media/hdd/movie/Fabled.ts"] = "v2"
	cb.mu.Unlock()
	rec2, _ := pic(cards["Fabled"], "240")
	if rec2.Code != 200 || bytes.Equal(rec1.Body.Bytes(), rec2.Body.Bytes()) {
		t.Errorf("a replaced cover file must give a new picture")
	}

	// Without a reader of cover files (another box, a server install) nothing changes.
	e.hub.Recordings = fb
	rec := call(e.hub.tvRow, "/x", map[string]string{"id": "films"})
	var out struct {
		Items []tvCard `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	for _, c := range out.Items {
		if c.I != "" {
			t.Errorf("no reader, no picture: %+v", c)
		}
	}
}

// The file side: only a cover that is surely the recording's, a real picture of a sane size, below the
// recording folders.
func TestMediaLocalCoverChecks(t *testing.T) {
	wc := mock.New()
	h := &Media{WC: wc, FS: wc.FS}
	ctx := context.Background()
	put := func(rel string, b []byte) string {
		wc.FS.Put(mock.Root+rel, string(b))
		return "/" + mock.Root + rel
	}
	pic := jpegOf(200, 300, color.RGBA{9, 9, 9, 255})
	a := put("A.ts", []byte("ts"))
	put("A.jpg", pic)
	b := put("B.ts", []byte("ts"))
	put("B.jpg", pic)
	put("B.mp4", []byte("video")) // another video with the same stem could own the picture
	c := put("C.ts", []byte("ts"))
	put("C.jpg", []byte("not a picture, only a name"))
	d := put("D.ts", []byte("ts"))
	none := put("E.ts", []byte("ts"))
	put("F.mp4", []byte("v"))
	put("F.jpg", pic)
	mp4 := "/" + mock.Root + "F.mp4"

	if !h.HasLocalCover(ctx, a) {
		t.Fatal("A has a cover file of its own")
	}
	if got, ver, ok := h.LocalCover(ctx, a); !ok || len(got) != len(pic) || ver == "" {
		t.Errorf("A: %d bytes, version %q, ok %v", len(got), ver, ok)
	}
	for name, p := range map[string]string{"a stem another video shares": b, "a file that is no picture": c, "no cover file": none, "a video file, not a recording": mp4, "outside the folders": "/etc/passwd", "a path with ..": "/" + mock.Root + "../../etc/x.ts"} {
		if _, _, ok := h.LocalCover(ctx, p); ok {
			t.Errorf("%s must give no cover", name)
		}
		// the look alone does not read the file: a file that is no picture is only found out when it is read
		if h.HasLocalCover(ctx, p) && name != "a file that is no picture" {
			t.Errorf("%s: the look must say no", name)
		}
	}
	// the list question: folders are read once, no file is opened; a shared stem and no cover say no
	have := h.LocalCoverPaths(ctx, []string{a, b, c, none, mp4, "/etc/x.ts"})
	if !have[a] || !have[c] || have[b] || have[none] || have[mp4] || have["/etc/x.ts"] {
		t.Errorf("LocalCoverPaths: %v", have) // c has a file named like a cover: whether it is a picture is found out when it is read
	}
	// a picture with too many pixels is not decoded
	old := maxCoverPixels
	maxCoverPixels = 100
	defer func() { maxCoverPixels = old }()
	put("D.jpg", pic)
	if _, _, ok := h.LocalCover(ctx, d); ok {
		t.Errorf("a picture of 60,000 pixels is over the bound of 100")
	}
	// an oversized file is refused before it is read
	big := bytes.Repeat([]byte{0xff}, maxCoverBytes+10)
	put("G.ts", []byte("ts"))
	put("G.jpg", big)
	if h.HasLocalCover(ctx, "/"+mock.Root+"G.ts") {
		t.Errorf("a file over %d bytes is no cover", maxCoverBytes)
	}
}

// The TV's Recordings page: every recording with a cover file of its own advertises it, also one in no film or
// series entry; the picture is served only for a recording the index knows.
func TestTVRecordingsCarryTheirCoverFiles(t *testing.T) {
	ctx := box.With(context.Background(), "main")
	fb := &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": {
		rec("Fabled", "Drama, USA 2011", 5),
		rec("Eine Serie", "Staffel 2, Folge 3: Der Fall", 30),
		rec("Irgendwas", "", 40), // in no entry
		rec("Ohne Bild", "Krimi, DEU 2019", 7),
	}}}
	e := newBoxEnv(t, fb)
	cb := &coverBoxes{fakeBoxes: fb, files: map[string][]byte{
		"/media/hdd/movie/Fabled.ts":    jpegOf(600, 400, color.RGBA{200, 30, 30, 255}),
		"/media/hdd/movie/Eine Serie.ts": jpegOf(300, 450, color.RGBA{30, 30, 200, 255}),
		"/media/hdd/movie/Irgendwas.ts":  jpegOf(300, 450, color.RGBA{30, 200, 30, 255}),
	}, vers: map[string]string{}}
	e.hub.Recordings = cb
	e.hub.Images = &enrich.ImageCache{Dir: t.TempDir(), MaxBytes: enrich.DefaultImageCacheBytes}
	user, _ := e.st.EnsureDefaultUser(ctx)
	r := httptest.NewRequest("GET", "/x", nil).WithContext(httpx.WithUser(ctx, user))
	rec := httptest.NewRecorder()
	e.hub.tvRecordings(rec, r)
	var out struct {
		Items []tvRecording `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	by := map[string]tvRecording{}
	for _, it := range out.Items {
		by[it.T] = it
	}
	for _, name := range []string{"Fabled", "Eine Serie", "Irgendwas"} {
		if !strings.HasPrefix(by[name].I, "/api/v1/library/image?rc=") || !strings.Contains(by[name].I, "w=240") {
			t.Errorf("%s has a cover file and advertises it: %+v", name, by[name])
		}
	}
	if by["Ohne Bild"].I != "" || len(out.Items) != 4 {
		t.Errorf("a recording without a cover file has none: %+v", by["Ohne Bild"])
	}

	// the address works, for a recording the index knows (also one in no entry) ...
	get := func(u string) (*httptest.ResponseRecorder, image.Config) {
		rq := httptest.NewRequest("GET", u, nil).WithContext(httpx.WithUser(ctx, user))
		rr := httptest.NewRecorder()
		e.hub.image(rr, rq)
		cfg, _, _ := image.DecodeConfig(bytes.NewReader(rr.Body.Bytes()))
		return rr, cfg
	}
	for _, name := range []string{"Fabled", "Irgendwas"} {
		rr, cfg := get(by[name].I)
		if rr.Code != 200 || cfg.Width != 240 || cfg.Height != 360 {
			t.Errorf("%s: %d %dx%d", name, rr.Code, cfg.Width, cfg.Height)
		}
	}
	// ... and for no other path, and not without a reader of cover files.
	for _, u := range []string{
		"/api/v1/library/image?rc=%2Fmedia%2Fhdd%2Fmovie%2FNichts.ts&w=240",
		"/api/v1/library/image?rc=%2Fetc%2Fpasswd&w=240",
		"/api/v1/library/image?rc=%2Fmedia%2Fhdd%2Fmovie%2FOhne+Bild.ts&w=240",
		"/api/v1/library/image?rc=%2Fmedia%2Fhdd%2Fmovie%2FFabled.ts&w=999",
	} {
		if rr, _ := get(u); rr.Code != 404 {
			t.Errorf("%s must be refused: %d", u, rr.Code)
		}
	}
	e.hub.Recordings = fb
	if rr, _ := get(by["Fabled"].I); rr.Code != 404 {
		t.Errorf("without a reader nothing is served: %d", rr.Code)
	}
}

// CoverFiles reads a folder once and leaves out a recording whose stem another main file shares.
func TestCoverFilesOfAFolder(t *testing.T) {
	wc := mock.New()
	for _, f := range []string{"A.ts", "A.jpg", "B.ts", "B.png", "C.ts", "C.jpg", "C.mp4", "D.ts", "D.jpg", "D.ts.trash", "E.ts", "F.ts", "F.jpg", "F.TS.trash"} {
		wc.FS.Put(mock.Root+f, "x")
	}
	got := recfs.CoverFiles(wc.FS, strings.TrimSuffix(mock.Root, "/"))
	for _, want := range []string{"A", "B", "D"} {
		if got[want] == "" {
			t.Errorf("%s has a cover file of its own: %v", want, got)
		}
	}
	for _, not := range []string{"C", "E", "F"} {
		if got[not] != "" {
			t.Errorf("%s has none that is surely its own: %v", not, got)
		}
	}
}
