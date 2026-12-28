package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/iptvprovider"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

func streamsHub(t *testing.T) (*Channels, *httptest.Server, *atomic.Int32) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte("data"))
	}))
	t.Cleanup(srv.Close)
	return &Channels{Store: st, WC: mock.New(), IPTV: &iptv.Fetcher{AllowLoopback: true}}, srv, &hits
}

func addStream(h *Channels, body string) *httptest.ResponseRecorder {
	return callProviders(h, h.addIPTVStream, "POST", "/api/v1/channels/iptv/streams", body)
}

// The address is asked once — not once for the check and again for the save —
// and the stream becomes an entry of the source "My streams" with the
// reference the form showed.
func TestIPTVStreamAddChecksTheAddressOnce(t *testing.T) {
	h, srv, hits := streamsHub(t)
	rec := addStream(h, `{"source":"My streams","name":"Camera","url":"`+srv.URL+`/live.ts","group":"Home"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("the address was asked %d times, want once", n)
	}
	var res iptvStreamResult
	json.Unmarshal(rec.Body.Bytes(), &res)
	if res.Check != iptv.ProbeOK || res.Streams != 1 || !res.Created || res.Provider.Kind != iptvprovider.KindStreams || res.Provider.Name != "My streams" {
		t.Fatalf("result: %+v", res)
	}
	want := "4097:0:1:0:0:0:0:0:0:0:" + strings.ReplaceAll(srv.URL+"/live.ts", ":", "%3a") + ":Camera"
	if res.Reference != want {
		t.Fatalf("reference %q, want %q", res.Reference, want)
	}

	// a second stream goes into the same source; the first is asked no more
	rec = addStream(h, `{"name":"Two","url":"`+srv.URL+`/two.ts"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("second: %d %s", rec.Code, rec.Body)
	}
	if n := hits.Load(); n != 2 {
		t.Fatalf("after the second stream the server was asked %d times, want 2", n)
	}
	res = iptvStreamResult{}
	json.Unmarshal(rec.Body.Bytes(), &res)
	if res.Streams != 2 || res.Created {
		t.Fatalf("second result: %+v", res)
	}
	// the same address again is refused before anything is asked
	rec = addStream(h, `{"name":"Again","url":"`+srv.URL+`/live.ts"}`)
	if rec.Code != http.StatusConflict || hits.Load() != 2 {
		t.Fatalf("duplicate: %d, asked %d times", rec.Code, hits.Load())
	}
}

// A bouquet made from My streams carries the stored identity; an entry of any
// other list never takes one from an attribute that is not valid.
func TestIPTVStreamEntryCarriesItsIdentity(t *testing.T) {
	h, srv, _ := streamsHub(t)
	ctx := httptest.NewRequest("GET", "/", nil).Context()
	_, byKey, err := h.twinServices(ctx)
	if err != nil || len(byKey) == 0 {
		t.Fatalf("no service in the mock: %v", err)
	}
	var guide string
	for _, s := range byKey {
		guide = s.ref
		break
	}
	rec := addStream(h, `{"name":"With guide","url":"`+srv.URL+`/g.ts","type":1,"guide":"`+guide+`"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}
	var res iptvStreamResult
	json.Unmarshal(rec.Body.Bytes(), &res)
	id, _ := iptv.StreamIdent(1, guide)
	if !strings.HasPrefix(res.Reference, id+":") || !strings.HasPrefix(res.Reference, "1:0:") {
		t.Fatalf("reference %q does not start with %q", res.Reference, id)
	}
	p, err := h.Store.IPTVProvider(ctx, res.Provider.ID)
	if err != nil {
		t.Fatal(err)
	}
	pl, err := iptv.Parse(strings.NewReader(iptvprovider.FileBody(p.Config)))
	if err != nil || len(pl.Entries) != 1 {
		t.Fatalf("list: %v %+v", err, pl)
	}
	if got := iptv.EntryRef(pl.Entries[0]); got+":With guide" != res.Reference {
		t.Fatalf("the bouquet would get %q, the form showed %q", got, res.Reference)
	}
}

func TestIPTVStreamValidation(t *testing.T) {
	h, srv, hits := streamsHub(t)
	for name, body := range map[string]string{
		"no name":       `{"name":"","url":"` + srv.URL + `/a.ts"}`,
		"bad scheme":    `{"name":"x","url":"ftp://h/a"}`,
		"no address":    `{"name":"x","url":""}`,
		"netcast 8193":  `{"name":"x","url":"` + srv.URL + `/a.ts","type":8193}`,
		"netcast 8739":  `{"name":"x","url":"` + srv.URL + `/a.ts","type":8739}`,
		"unknown guide": `{"name":"x","url":"` + srv.URL + `/a.ts","guide":"1:0:1:FFFF:FFFF:FFFF:FFFF:0:0:0:"}`,
	} {
		if rec := addStream(h, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("a refused stream asked the address %d times", hits.Load())
	}
}

func TestStreamRefMatchesTheMock(t *testing.T) {
	got, ok := iptv.StreamRef(4097, "1:0:19:283D:3FB:1:C00000:0:0:0:", "rtsp://192.0.2.80/stream1", "Teststream")
	want := "4097:0:19:283D:3FB:1:C00000:0:0:0:rtsp%3a//192.0.2.80/stream1:Teststream"
	if !ok || got != want {
		t.Fatalf("%q %v, want %q", got, ok, want)
	}
	if _, ok := iptv.StreamRef(8739, "", "http://a/b", "x"); ok {
		t.Fatal("8739 must not be offered")
	}
	if iptv.ValidIdent("8193:0:1:0:0:0:0:0:0:0") || !iptv.ValidIdent("1:0:19:283D:3FB:1:C00000:0:0:0") {
		t.Fatal("ValidIdent")
	}
}

// F-046: two adds that overlap in the address check both end up in My streams.
func TestIPTVStreamTwoOverlappingAddsKeepBothStreams(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	arrived := make(chan struct{}, 2)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived <- struct{}{}
		<-release
		w.Write([]byte("data"))
	}))
	t.Cleanup(srv.Close)
	h := &Channels{Store: st, WC: mock.New(), IPTV: &iptv.Fetcher{AllowLoopback: true}}
	// a seed, so that the source exists and both adds read the same list
	seed := addStreamNoProbe(h, `{"name":"Seed","url":"rtsp://cam.example/seed"}`)
	if seed.Code != http.StatusCreated {
		t.Fatalf("seed: %d %s", seed.Code, seed.Body)
	}
	codes := make(chan int, 2)
	for _, n := range []string{"a", "b"} {
		go func(n string) { codes <- addStream(h, `{"name":"`+n+`","url":"`+srv.URL+`/`+n+`.ts"}`).Code }(n)
	}
	<-arrived
	<-arrived
	close(release)
	for i := 0; i < 2; i++ {
		if c := <-codes; c != http.StatusCreated {
			t.Fatalf("add: %d", c)
		}
	}
	list, _ := st.IPTVProviders(context.Background())
	var src store.IPTVProvider
	for _, p := range list {
		if p.Kind == iptvprovider.KindStreams {
			src, _ = st.IPTVProvider(context.Background(), p.ID)
		}
	}
	pl, _ := iptv.Parse(strings.NewReader(iptvprovider.FileBody(src.Config)))
	if len(pl.Entries) != 3 {
		t.Fatalf("My streams holds %d streams, want 3", len(pl.Entries))
	}
}

func addStreamNoProbe(h *Channels, body string) *httptest.ResponseRecorder { return addStream(h, body) }
