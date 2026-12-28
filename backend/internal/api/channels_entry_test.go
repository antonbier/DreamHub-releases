package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// B2: editing an entry's address, service type and guide.

const (
	streamCam  = `4097:0:1:0:0:0:0:0:0:0:http%3a//user%3asecret@cam.example/live.m3u8`
	streamNews = `4097:0:1:0:0:0:0:0:0:0:http%3a//news.example/live.m3u8`
	netcastRef = `8193:256:0:100:1:14:400000:0:0:0:netcastserver_x%3a//foo`
	entryZDF   = `1:0:19:2B66:3F3:1:C00000:0:0:0:`
	erste      = `1:0:19:283D:3FB:1:C00000:0:0:0:`
)

// entryBouquet makes a bouquet with two streams, a Netcast placeholder and a
// tuner channel, and returns it with the entries as the box lists them.
func entryBouquet(t *testing.T, e *env, name string) (string, entriesResp) {
	t.Helper()
	ref := e.createBouquet(t, name)
	d := `{"ref":` + jsonStr(ref) + `,"kind":"tv","entries":[
		{"ref":` + jsonStr(streamCam) + `,"name":"Cam"},
		{"ref":` + jsonStr(streamNews) + `,"name":"Das Erste"},
		{"ref":` + jsonStr(netcastRef) + `,"name":"Placeholder"},
		{"ref":` + jsonStr(entryZDF) + `,"name":"ZDF HD"}]}`
	e.planAndApply(t, "/api/v1/channels/bouquet/plan", d, 200)
	return ref, e.entries(t, ref)
}

func entryBody(bouquet, ref, fields string) string {
	return `{"edits":[{"bouquet":` + jsonStr(bouquet) + `,"ref":` + jsonStr(ref) + `,` + fields + `}]}`
}

func TestChannels_EntryEditChangesAddressTypeAndGuideInPlace(t *testing.T) {
	e := newEnvWith(t, mock.New())
	bq, before := entryBouquet(t, e, "Streams")
	cam := before.Entries[0]
	backups := e.backupCount(t)

	body := entryBody(bq, cam.Ref, `"url":"https://secret:pw@new.example/a.m3u8","type":1,"guide":`+jsonStr(erste))
	_, raw := e.do(t, "POST", "/api/v1/channels/entries/plan", body, nil) // the preview, as the screen reads it
	e.planAndApply(t, "/api/v1/channels/entries/plan", body, 200)
	if n := e.backupCount(t) - backups; n != 1 {
		t.Fatalf("one plan, one backup; got %d", n)
	}
	got := e.entries(t, bq).Entries
	if len(got) != len(before.Entries) {
		t.Fatalf("entries: %d, was %d", len(got), len(before.Entries))
	}
	want := `1:0:19:283D:3FB:1:C00000:0:0:0:https%3a//secret%3apw@new.example/a.m3u8:Cam`
	if got[0].Ref != want || got[0].Name != "Cam" {
		t.Fatalf("first entry: %q (%q), want %q at the same place", got[0].Ref, got[0].Name, want)
	}
	for i := 1; i < len(got); i++ {
		if got[i].Ref != before.Entries[i].Ref {
			t.Errorf("entry %d changed", i)
		}
	}
	// The preview names the host, never the address with its login.
	if r := string(raw); strings.Contains(r, "secret") || strings.Contains(r, "a.m3u8") {
		t.Fatalf("the plan must not carry the address or its login: %s", raw)
	}
	if r := string(raw); !strings.Contains(r, "new.example") || !strings.Contains(r, "channel.entry.address") || !strings.Contains(r, "channel.entry.type") || !strings.Contains(r, "channel.entry.guide") {
		t.Fatalf("the plan should name the three changes: %s", raw)
	}
}

func TestChannels_EntryEditLocksTunerAndNetcast(t *testing.T) {
	e := newEnvWith(t, mock.New())
	bq, before := entryBouquet(t, e, "Streams")
	for _, i := range []int{2, 3} { // the placeholder and the tuner channel
		resp, b := e.do(t, "POST", "/api/v1/channels/entries/plan", entryBody(bq, before.Entries[i].Ref, `"url":"http://x.example/a"`), nil)
		if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "channels_entry_locked") {
			t.Errorf("entry %d: %d %s", i, resp.StatusCode, b)
		}
	}
	var info struct {
		Entries []struct {
			Kind, Locked string
		}
	}
	body := `{"entries":[{"bouquet":` + jsonStr(bq) + `,"ref":` + jsonStr(before.Entries[2].Ref) + `},{"bouquet":` + jsonStr(bq) + `,"ref":` + jsonStr(before.Entries[3].Ref) + `},{"bouquet":` + jsonStr(bq) + `,"ref":` + jsonStr(before.Entries[0].Ref) + `}]}`
	e.json(t, "POST", "/api/v1/channels/entries/info", body, nil, 200, &info)
	if info.Entries[0].Locked != "netcast" || info.Entries[1].Locked != "tuner" || info.Entries[2].Locked != "" || info.Entries[2].Kind != "iptv" {
		t.Fatalf("info: %+v", info.Entries)
	}
}

func TestChannels_EntryInfoMasksTheLoginAndListsOtherBouquets(t *testing.T) {
	e := newEnvWith(t, mock.New())
	bq, before := entryBouquet(t, e, "Streams")
	// the same entry in a second bouquet
	other := e.createBouquet(t, "More")
	e.planAndApply(t, "/api/v1/channels/bouquet/plan",
		`{"ref":`+jsonStr(other)+`,"kind":"tv","entries":[{"ref":`+jsonStr(before.Entries[0].Ref)+`,"name":"Cam"}]}`, 200)
	var info struct {
		Entries []struct {
			Address  string
			HasLogin bool
			UsedIn   []struct{ BouquetName string }
		}
	}
	e.json(t, "POST", "/api/v1/channels/entries/info", `{"entries":[{"bouquet":`+jsonStr(bq)+`,"ref":`+jsonStr(before.Entries[0].Ref)+`}]}`, nil, 200, &info)
	x := info.Entries[0]
	// the address field never carries the login (the reference is the list's own, as GET /channels/bouquet has it)
	if x.Address != "http://cam.example/live.m3u8" || !x.HasLogin || len(x.UsedIn) != 1 || x.UsedIn[0].BouquetName != "More (TV)" {
		t.Fatalf("info: %+v", x)
	}
}

func TestChannels_EntryEditEverywhereReachesTheSameEntry(t *testing.T) {
	e := newEnvWith(t, mock.New())
	bq, before := entryBouquet(t, e, "Streams")
	other := e.createBouquet(t, "More")
	e.planAndApply(t, "/api/v1/channels/bouquet/plan",
		`{"ref":`+jsonStr(other)+`,"kind":"tv","entries":[{"ref":`+jsonStr(before.Entries[0].Ref)+`,"name":"Cam"}]}`, 200)
	backups := e.backupCount(t)
	body := strings.TrimSuffix(entryBody(bq, before.Entries[0].Ref, `"url":"http://two.example/a"`), "}") + `,"everywhere":true}`
	e.planAndApply(t, "/api/v1/channels/entries/plan", body, 200)
	if n := e.backupCount(t) - backups; n != 1 {
		t.Fatalf("one plan over two bouquets, one backup; got %d", n)
	}
	for _, ref := range []string{bq, other} {
		if got := e.entries(t, ref).Entries[0].Ref; !strings.Contains(got, "two.example") {
			t.Errorf("%s still has %q", ref, got)
		}
	}
}

func TestChannels_EntryEditFailureRestoresTheBackup(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	bq, before := entryBouquet(t, e, "Streams")
	// the new entry is added, the old one cannot be removed
	m.FailEditor = "removeservice"
	body := entryBody(bq, before.Entries[0].Ref, `"url":"http://one.example/a"`)
	_, b := e.planAndApply(t, "/api/v1/channels/entries/plan", body, http.StatusConflict)
	if !strings.Contains(string(b), "channels_restored") || m.Restores != 1 {
		t.Fatalf("expected a restore: %s (restores %d)", b, m.Restores)
	}
	got := e.entries(t, bq).Entries
	if len(got) != len(before.Entries) {
		t.Fatalf("the bouquet has %d entries, was %d", len(got), len(before.Entries))
	}
	for i := range got {
		if got[i].Ref != before.Entries[i].Ref {
			t.Errorf("entry %d is not as before", i)
		}
	}
}

func TestChannels_EntryEditRefusesWhatWouldDuplicateOrChangeNothing(t *testing.T) {
	e := newEnvWith(t, mock.New())
	bq, before := entryBouquet(t, e, "Streams")
	// Cam to News's address: the bouquet has it already
	resp, b := e.do(t, "POST", "/api/v1/channels/entries/plan", entryBody(bq, before.Entries[0].Ref, `"url":"http://news.example/live.m3u8"`), nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "channels_entry_exists") {
		t.Errorf("duplicate: %d %s", resp.StatusCode, b)
	}
	// the same address and no guide, type or anything else
	resp, b = e.do(t, "POST", "/api/v1/channels/entries/plan", entryBody(bq, before.Entries[1].Ref, `"url":"http://news.example/live.m3u8","type":4097`), nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "channels_unchanged") {
		t.Errorf("unchanged: %d %s", resp.StatusCode, b)
	}
	// validation: a bad scheme, an unknown guide, nothing to change
	for name, c := range map[string]struct{ fields, code string }{
		"scheme": {`"url":"ftp://x.example/a"`, "scheme"},
		"type":   {`"type":8193`, "invalid"},
		"guide":  {`"guide":"1:0:19:FFFF:1:1:1:0:0:0:"`, "not_found"},
		"empty":  {`"url":""`, "required"},
	} {
		resp, b := e.do(t, "POST", "/api/v1/channels/entries/plan", entryBody(bq, before.Entries[0].Ref, c.fields), nil)
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), c.code) {
			t.Errorf("%s: %d %s", name, resp.StatusCode, b)
		}
	}
}

func TestChannels_EntryGuideForManyTakesProposalsFromTheName(t *testing.T) {
	e := newEnvWith(t, mock.New())
	bq, before := entryBouquet(t, e, "Streams")
	var prop struct {
		Proposals []struct {
			Ref  string
			Name string
			Sure *struct{ Ref, Name string }
		}
	}
	body := `{"entries":[{"bouquet":` + jsonStr(bq) + `,"ref":` + jsonStr(before.Entries[1].Ref) + `},{"bouquet":` + jsonStr(bq) + `,"ref":` + jsonStr(before.Entries[0].Ref) + `},{"bouquet":` + jsonStr(bq) + `,"ref":` + jsonStr(before.Entries[3].Ref) + `}]}`
	e.json(t, "POST", "/api/v1/channels/entries/guide-proposals", body, nil, 200, &prop)
	// "Das Erste" is sure; "Cam" has none; the tuner channel gets no proposal
	if len(prop.Proposals) != 2 || prop.Proposals[0].Sure == nil || prop.Proposals[0].Sure.Ref != erste || prop.Proposals[1].Sure != nil {
		t.Fatalf("proposals: %+v", prop.Proposals)
	}
	// two guides at once, one plan; then the entry shows it in the info
	many := `{"edits":[{"bouquet":` + jsonStr(bq) + `,"ref":` + jsonStr(before.Entries[1].Ref) + `,"guide":` + jsonStr(erste) + `},{"bouquet":` + jsonStr(bq) + `,"ref":` + jsonStr(before.Entries[0].Ref) + `,"guide":` + jsonStr(entryZDF) + `}]}`
	backups := e.backupCount(t)
	e.planAndApply(t, "/api/v1/channels/entries/plan", many, 200)
	if n := e.backupCount(t) - backups; n != 1 {
		t.Fatalf("one backup, got %d", n)
	}
	got := e.entries(t, bq).Entries
	if !strings.HasPrefix(got[0].Ref, "4097:0:19:2B66:3F3:1:C00000:0:0:0:") || !strings.HasPrefix(got[1].Ref, "4097:0:19:283D:3FB:1:C00000:0:0:0:") {
		t.Fatalf("guides: %q %q", got[0].Ref, got[1].Ref)
	}
	var info struct {
		Entries []struct{ Guide *struct{ Name string } }
	}
	e.json(t, "POST", "/api/v1/channels/entries/info", `{"entries":[{"bouquet":`+jsonStr(bq)+`,"ref":`+jsonStr(got[1].Ref)+`}]}`, nil, 200, &info)
	if info.Entries[0].Guide == nil || info.Entries[0].Guide.Name != "Das Erste HD" {
		t.Fatalf("info guide: %+v", info.Entries)
	}
	// and the guide can be taken away again
	off := entryBody(bq, got[1].Ref, `"guide":""`)
	e.planAndApply(t, "/api/v1/channels/entries/plan", off, 200)
	if r := e.entries(t, bq).Entries[1].Ref; !strings.HasPrefix(r, "4097:0:1:0:0:0:0:0:0:0:") {
		t.Fatalf("guide not removed: %q", r)
	}
}

// F-033: two previews made before either apply pick the same own identity for
// the same stream address; the second apply must ask for a new preview, whose
// identity differs from the first.
func TestChannels_TwoPlansNeverGiveTwoEntriesTheSameOwnIdentity(t *testing.T) {
	e := newEnv(t)
	const ref = "4097:0:1:0:0:0:0:0:0:0:http%3a//stream.invalid/example"
	makeEntry := func(label string) string {
		bouquet := e.createBouquet(t, label)
		e.planAndApply(t, "/api/v1/channels/bouquet/plan", `{"ref":`+jsonStr(bouquet)+`,"kind":"tv","entries":[{"ref":`+jsonStr(ref)+`,"name":`+jsonStr(label)+`}]}`, 200)
		return bouquet
	}
	a, b := makeEntry("One stream"), makeEntry("Another stream")
	var pa, pb planResp
	e.json(t, "POST", "/api/v1/channels/entries/plan", entryBody(a, e.entries(t, a).Entries[0].Ref, `"own":true`), nil, 200, &pa)
	e.json(t, "POST", "/api/v1/channels/entries/plan", entryBody(b, e.entries(t, b).Entries[0].Ref, `"own":true`), nil, 200, &pb)
	e.json(t, "POST", "/api/v1/plans/"+pa.Plan.ID+"/apply", "", nil, 200, nil)
	e.json(t, "POST", "/api/v1/plans/"+pb.Plan.ID+"/apply", "", nil, 409, nil) // plan_stale
	identity := func(bouquet string) string {
		return strings.Join(strings.Split(e.entries(t, bouquet).Entries[0].Ref, ":")[3:7], ":")
	}
	e.planAndApply(t, "/api/v1/channels/entries/plan", entryBody(b, e.entries(t, b).Entries[0].Ref, `"own":true`), 200)
	if x, y := identity(a), identity(b); x == y || !strings.HasSuffix(x, "D1AB0000") || !strings.HasSuffix(y, "D1AB0000") {
		t.Fatalf("identities: %s %s", x, y)
	}
}
