package hubs

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// entryEnv puts one internet channel into a new bouquet of the mock, as the
// bouquet panel would.
func entryEnv(t *testing.T) (*matchEnv, webcontrol.BouquetEditor, string, string, string) {
	t.Helper()
	e := newMatchEnv(t)
	e.h.Channels.Plans = plan.NewService(e.h.Channels.Store, nil)
	ed := e.h.Channels.WC.(webcontrol.BouquetEditor)
	id := e.idOf(t, "netcast:bigtv", "Alpen Journal")
	en, ok := e.h.entryOf(e.ctx, "netcast:bigtv", id)
	if !ok {
		t.Fatal("no entry")
	}
	if err := ed.AddBouquet(e.ctx, "Mine", false); err != nil {
		t.Fatal(err)
	}
	bs, _ := e.h.Channels.allBouquets(e.ctx)
	bref := ""
	for _, b := range bs {
		if strings.HasPrefix(b.Name, "Mine") {
			bref = b.Ref
		}
	}
	if bref == "" {
		t.Fatal("no bouquet")
	}
	if err := ed.AddToBouquet(e.ctx, bref, iptv.EntryRef(en), "", en.Name); err != nil {
		t.Fatal(err)
	}
	return e, ed, bref, id, en.Name
}

func TestChannelBouquetsFindsTheEntry(t *testing.T) {
	e, _, bref, id, _ := entryEnv(t)
	code, out := e.post(t, e.h.channelBouquets, `{"provider":"netcast:bigtv","channel":`+jsonQ(id)+`}`, e.admin)
	list, _ := out["bouquets"].([]any)
	if code != 200 || len(list) != 1 || list[0].(map[string]any)["bouquet"] != bref {
		t.Fatalf("%d %v", code, out)
	}
	// the same channel of another source finds the same entry
	src, _ := e.sourcesOf(t, "netcast:bigtv", "Alpen Journal")
	p, c := otherSource(t, src, "netcast:bigtv")
	_, out = e.post(t, e.h.channelBouquets, `{"provider":`+jsonQ(p)+`,"channel":`+jsonQ(c)+`}`, e.admin)
	if l, _ := out["bouquets"].([]any); len(l) != 1 {
		t.Errorf("from another source: %v", out)
	}
	_, out = e.post(t, e.h.channelBouquets, `{"provider":"netcast:bigtv","channel":"zzz"}`, e.admin)
	if l, ok := out["bouquets"].([]any); !ok || len(l) != 0 {
		t.Errorf("unknown channel: %v", out)
	}
}

func TestChannelFindNamesTheSourceOfAnEntry(t *testing.T) {
	e, _, _, id, name := entryEnv(t)
	en, ok := e.h.entryOf(e.ctx, "netcast:bigtv", id)
	if !ok {
		t.Fatal("entry not found")
	}
	code, out := e.post(t, e.h.channelFind, `{"ref":`+jsonQ(iptv.EntryRef(en))+`}`, e.admin)
	if code != 200 || out["provider"] != "netcast:bigtv" || out["channel"] != id || out["name"] != name {
		t.Fatalf("%d %v", code, out)
	}
	if code, _ := e.post(t, e.h.channelFind, `{"ref":`+jsonQ(iptv.Ref("http://nowhere.invalid/x.m3u8"))+`}`, e.admin); code != 404 {
		t.Errorf("a stream no source holds: %d", code)
	}
	if code, _ := e.post(t, e.h.channelFind, `{"ref":"1:0:1:2:3:4:5:0:0:0:"}`, e.admin); code != 400 {
		t.Errorf("a tuner channel: %d", code)
	}
}

// The box's channel list shows the internet channels of its bouquets too
// (the filter "IPTV"), each once, with the bouquets it is in.
func TestAllChannelsListsTheStreamsOfBouquets(t *testing.T) {
	e, _, _, _, name := entryEnv(t)
	req := func(query string) map[string]any {
		r := httptest.NewRequest("GET", "/x"+query, nil).WithContext(httpx.WithUser(e.ctx, e.admin))
		rec := httptest.NewRecorder()
		e.h.Channels.all(rec, r)
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	for _, c := range req("")["channels"].([]any) {
		if c.(map[string]any)["name"] == name {
			t.Fatalf("streams are listed only when asked for: %v", c)
		}
	}
	out := req("?streams=1")
	var found int
	for _, c := range out["channels"].([]any) {
		m := c.(map[string]any)
		if m["name"] == name {
			found++
			if m["stream"] != "netcast" || m["kind"] != "tv" {
				t.Errorf("stream entry: %v", m)
			}
			if b, _ := m["bouquets"].([]any); len(b) != 1 || !strings.HasPrefix(b[0].(string), "Mine") {
				t.Errorf("bouquets: %v", m["bouquets"])
			}
		} else if m["stream"] != nil {
			t.Errorf("a box channel marked as a stream: %v", m)
		}
	}
	if found != 1 {
		t.Errorf("the stream is listed %d times", found)
	}
}

func otherSource(t *testing.T, src map[string]any, not string) (string, string) {
	t.Helper()
	for _, s := range src["sources"].([]any) {
		m := s.(map[string]any)
		if m["provider"] != not {
			return m["provider"].(string), m["channel"].(string)
		}
	}
	t.Fatal("no second source")
	return "", ""
}

func (e *matchEnv) apply(t *testing.T, out map[string]any) {
	t.Helper()
	id := out["plan"].(map[string]any)["id"].(string)
	if _, err := e.h.Channels.Plans.Apply(e.ctx, e.admin, id); err != nil {
		t.Fatal(err)
	}
}

// Rename an entry, then "Use this one": each is a plan, the entry stays where
// it is, and nothing changes before the plan is applied.
func TestChannelEntryPlan(t *testing.T) {
	e, _, bref, id, _ := entryEnv(t)
	before, _ := e.h.Channels.WC.Services(e.ctx, bref)

	code, out := e.post(t, e.h.channelEntryPlan, `{"bouquet":`+jsonQ(bref)+`,"ref":`+jsonQ(before[0].ServiceReference)+`,"name":"Alpen 1"}`, e.admin)
	if code != 200 {
		t.Fatalf("rename: %d %v", code, out)
	}
	if now, _ := e.h.Channels.WC.Services(e.ctx, bref); now[0].ServiceName != before[0].ServiceName {
		t.Fatal("changed before apply")
	}
	e.apply(t, out)
	after, _ := e.h.Channels.WC.Services(e.ctx, bref)
	if len(after) != 1 || after[0].ServiceName != "Alpen 1" || iptv.URLPart(after[0].ServiceReference) != iptv.URLPart(before[0].ServiceReference) {
		t.Fatalf("renamed: %+v", after)
	}

	src, _ := e.sourcesOf(t, "netcast:bigtv", "Alpen Journal")
	p, c := otherSource(t, src, "netcast:bigtv")
	body := `{"bouquet":` + jsonQ(bref) + `,"ref":` + jsonQ(after[0].ServiceReference) + `,"use":{"provider":` + jsonQ(p) + `,"channel":` + jsonQ(c) + `}}`
	code, out = e.post(t, e.h.channelEntryPlan, body, e.admin)
	if code != 200 {
		t.Fatalf("use: %d %v", code, out)
	}
	e.apply(t, out)
	used, _ := e.h.Channels.WC.Services(e.ctx, bref)
	if len(used) != 1 || used[0].ServiceName != "Alpen 1" || iptv.URLPart(used[0].ServiceReference) == iptv.URLPart(after[0].ServiceReference) {
		t.Fatalf("used: %+v", used)
	}
	if got := used[0].ServiceReference; strings.Count(got, "Alpen 1") != 1 {
		t.Errorf("the name is baked in once: %q", got)
	}
	// the same stream again changes nothing
	if code, _ = e.post(t, e.h.channelEntryPlan, `{"bouquet":`+jsonQ(bref)+`,"ref":`+jsonQ(used[0].ServiceReference)+`,"use":{"provider":`+jsonQ(p)+`,"channel":`+jsonQ(c)+`}}`, e.admin); code != 409 {
		t.Errorf("same stream: %d", code)
	}
	// an entry that is not there, a name that is empty
	if code, _ = e.post(t, e.h.channelEntryPlan, `{"bouquet":`+jsonQ(bref)+`,"ref":"1:0:1:0:0:0:0:0:0:0:","name":"x"}`, e.admin); code != 409 {
		t.Errorf("gone: %d", code)
	}
	if code, _ = e.post(t, e.h.channelEntryPlan, `{"bouquet":`+jsonQ(bref)+`,"ref":`+jsonQ(used[0].ServiceReference)+`}`, e.admin); code != 400 {
		t.Errorf("nothing asked: %d", code)
	}
	_ = id
}

func jsonQ(s string) string { b, _ := json.Marshal(s); return string(b) }
