package hubs

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

const vavooRef = "4097:0:1:0:0:0:0:0:0:0:http%3a//127.0.0.1%3a4323/vavoo?url=https%253A%252F%252Fvavoo.to%252Fp%252Fab:ARTE"

type fakeProxy struct {
	installed, running bool
	ensured            int
	err                error
}

func (f *fakeProxy) Ensure(context.Context) error {
	f.ensured++
	if f.err == nil {
		f.running = true
	}
	return f.err
}
func (f *fakeProxy) Running() bool   { return f.running }
func (f *fakeProxy) Installed() bool { return f.installed }

// channelsWithVavoo is a hub on the mock box whose first bouquet holds a Vavoo
// entry (when withEntry) and whose proxy is the fake.
func channelsWithVavoo(t *testing.T, withEntry bool, p *fakeProxy) *Channels {
	t.Helper()
	wc := mock.New()
	if withEntry {
		bs, err := wc.Bouquets(context.Background())
		if err != nil || len(bs) == 0 {
			t.Fatal("no bouquet", err)
		}
		if err := wc.AddToBouquet(context.Background(), bs[0].ServiceReference, vavooRef, "", "ARTE"); err != nil {
			t.Fatal(err)
		}
	}
	return &Channels{WC: wc, Vavoo: p, MemAvailable: func() int { return 1000 }}
}

func TestVavooProxy_StartsOnlyWhenNeeded(t *testing.T) {
	ctx := context.Background()

	// no Vavoo entry in any bouquet: nothing is started, the line says so
	p := &fakeProxy{installed: true}
	h := channelsWithVavoo(t, false, p)
	if h.keepVavoo(ctx, nil) || p.ensured != 0 {
		t.Fatalf("started without a Vavoo entry: %d", p.ensured)
	}
	if st := h.vavooStatus(ctx); st.State != "notNeeded" || st.Entries != 0 {
		t.Fatalf("status: %+v", st)
	}

	// an entry: started once, then left alone while it runs
	p = &fakeProxy{installed: true}
	h = channelsWithVavoo(t, true, p)
	if st := h.vavooStatus(ctx); st.State != "stopped" || st.Entries != 1 || st.MemoryMB != 40 {
		t.Fatalf("status before: %+v", st)
	}
	h.keepVavoo(ctx, nil)
	h.keepVavoo(ctx, nil)
	if p.ensured != 1 {
		t.Fatalf("ensured %d times, want 1", p.ensured)
	}
	if st := h.vavooStatus(ctx); st.State != "running" {
		t.Fatalf("status after: %+v", st)
	}
}

func TestVavooProxy_HeldBack(t *testing.T) {
	ctx := context.Background()

	// the addon is not here (another machine, or not installed)
	p := &fakeProxy{}
	h := channelsWithVavoo(t, true, p)
	if h.keepVavoo(ctx, nil) || h.vavooStatus(ctx).State != "unavailable" {
		t.Fatal("started without the addon")
	}
	p.installed = true
	h.VavooHere = func(context.Context) bool { return false }
	if h.keepVavoo(ctx, nil) || h.vavooStatus(ctx).State != "unavailable" {
		t.Fatal("started for a box on another machine")
	}

	// too little memory
	p = &fakeProxy{installed: true}
	h = channelsWithVavoo(t, true, p)
	h.MemAvailable = func() int { return 90 }
	if h.keepVavoo(ctx, nil) || h.vavooStatus(ctx).State != "lowMemory" {
		t.Fatal("started with 90 MB free")
	}

	// a failing start is reported once per look, never loops
	p = &fakeProxy{installed: true, err: errors.New("no")}
	h = channelsWithVavoo(t, true, p)
	h.keepVavoo(ctx, nil)
	if p.ensured != 1 {
		t.Fatalf("ensured %d", p.ensured)
	}
}

func TestVavooProxy_StartNowAndRoutes(t *testing.T) {
	p := &fakeProxy{installed: true}
	h := channelsWithVavoo(t, false, p)

	rec := httptest.NewRecorder()
	h.startVavooProxy(rec, httptest.NewRequest("POST", "/api/v1/channels/vavoo-proxy/start", nil))
	var st VavooStatus
	json.Unmarshal(rec.Body.Bytes(), &st)
	if rec.Code != 200 || p.ensured != 1 || st.State != "running" {
		t.Fatalf("start now: %d %+v", rec.Code, st)
	}

	h.MemAvailable = func() int { return 50 }
	p2 := &fakeProxy{installed: true}
	h.Vavoo = p2
	rec = httptest.NewRecorder()
	h.startVavooProxy(rec, httptest.NewRequest("POST", "/", nil))
	if rec.Code != 409 || p2.ensured != 0 {
		t.Fatalf("low memory: %d", rec.Code)
	}

	// the permission: only channel managers may start it
	if got := h.Perms()["POST /api/v1/channels/vavoo-proxy/start"]; got == "" {
		t.Fatal("start now needs channels.manage")
	}
}

func TestVavooEntriesMarkedInBouquetAndAll(t *testing.T) {
	h := channelsWithVavoo(t, true, &fakeProxy{installed: true})
	ctx := context.Background()
	bs, _ := h.WC.Bouquets(ctx)
	rec := httptest.NewRecorder()
	h.bouquet(rec, httptest.NewRequest("GET", "/api/v1/channels/bouquet?ref="+url.QueryEscape(bs[0].ServiceReference), nil).WithContext(ctx))
	var body struct {
		Entries []BouquetEntry `json:"entries"`
	}
	json.Unmarshal(rec.Body.Bytes(), &body)
	n := 0
	for _, e := range body.Entries {
		if e.Vavoo {
			n++
			if e.Stream != "iptv" {
				t.Errorf("stream = %q", e.Stream)
			}
		}
	}
	if n != 1 {
		t.Fatalf("vavoo entries marked: %d", n)
	}
}

// The preview names what an internet entry is, so it shows the same badge as
// the list (C1).
func TestDiffBouquet_ChangesCarryTheBadge(t *testing.T) {
	cur := []webcontrol.Service{
		{ServiceReference: vavooRef, ServiceName: "ARTE"},
		{ServiceReference: "1:0:19:283D:3FB:1:C00000:0:0:0:", ServiceName: "ZDF HD"},
	}
	d := diffBouquet(cur, []DraftEntry{{Ref: "1:0:19:283D:3FB:1:C00000:0:0:0:", Name: "ZDF HD"}})
	if len(d.changes) != 1 || d.changes[0].Type != "channel.remove" {
		t.Fatalf("changes: %+v", d.changes)
	}
	c := d.changes[0].Before.(ChannelChange)
	if c.Stream != "iptv" || !c.Vavoo {
		t.Errorf("a removed Vavoo entry: %+v", c)
	}
	d = diffBouquet(cur[1:], []DraftEntry{{Ref: "1:0:19:283D:3FB:1:C00000:0:0:0:", Name: "ZDF HD"}, {Ref: vavooRef, Name: "ARTE"}})
	c = d.changes[0].After.(ChannelChange)
	if d.changes[0].Type != "channel.add" || c.Stream != "iptv" || !c.Vavoo {
		t.Errorf("an added Vavoo entry: %+v", d.changes[0])
	}
}

// Two internet streams share the first ten fields of their references; a
// draft with both must not read as a duplicate.
func TestDraftKeySeparatesStreams(t *testing.T) {
	a := "4097:0:1:0:0:0:0:0:0:0:http%3a//127.0.0.1%3a4323/vavoo?url=a:ATV"
	b := "4097:0:1:0:0:0:0:0:0:0:http%3a//127.0.0.1%3a4323/vavoo?url=b:ATV 2"
	if draftKey(a) == draftKey(b) {
		t.Fatal("two streams are one channel")
	}
	if draftKey(a) != draftKey(a+"") || draftKey("1:0:19:283D:3FB:1:C00000:0:0:0:") != draftKey("1:0:19:283D:3FB:1:C00000:0:0:0::ARD") {
		t.Fatal("a name after the reference must not matter")
	}
	d := bouquetDraft{Ref: "r", Kind: "tv", Entries: []DraftEntry{{Ref: a, Name: "ATV"}, {Ref: b, Name: "ATV 2"}}}
	if errs := d.validate(); len(errs) > 0 {
		t.Fatalf("validate: %v", errs)
	}
}
