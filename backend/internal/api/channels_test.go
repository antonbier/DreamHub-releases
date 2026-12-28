package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	atmock "github.com/antonbier/DreamHub/backend/internal/autotimer/mock"
	"github.com/antonbier/DreamHub/backend/internal/boxes"
	srmock "github.com/antonbier/DreamHub/backend/internal/serienrecorder/mock"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

type channelList struct {
	Channels []struct {
		Ref      string   `json:"ref"`
		Name     string   `json:"name"`
		Provider string   `json:"provider"`
		Kind     string   `json:"kind"`
		Quality  string   `json:"quality"`
		New      bool     `json:"new"`
		Bouquets []string `json:"bouquets"`
	} `json:"channels"`
}

func TestChannels_BouquetsAndEntries(t *testing.T) {
	e := newEnv(t)
	var list struct {
		Bouquets []struct {
			Ref   string `json:"ref"`
			Name  string `json:"name"`
			Kind  string `json:"kind"`
			Count int    `json:"count"`
		} `json:"bouquets"`
		Editor bool `json:"editor"`
	}
	e.json(t, "GET", "/api/v1/channels/bouquets", "", nil, 200, &list)
	if len(list.Bouquets) != 2 || list.Bouquets[0].Kind != "tv" || list.Bouquets[1].Kind != "radio" || !list.Editor {
		t.Fatalf("bouquets: %+v", list)
	}
	if list.Bouquets[1].Count != 4 {
		t.Fatalf("radio favourites: 4 stations and a heading, counted %d", list.Bouquets[1].Count)
	}
	var radio struct {
		Entries []struct {
			Name   string `json:"name"`
			Marker bool   `json:"marker"`
		} `json:"entries"`
	}
	e.json(t, "GET", "/api/v1/channels/bouquet?ref="+urlq(list.Bouquets[1].Ref), "", nil, 200, &radio)
	if len(radio.Entries) != 5 || !radio.Entries[1].Marker {
		t.Fatalf("radio entries with their heading: %+v", radio)
	}
}

func TestChannels_FindsNewAndUnusedChannels(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	var first channelList
	e.json(t, "GET", "/api/v1/channels/all", "", nil, 200, &first)
	byName := map[string]int{}
	for i, c := range first.Channels {
		byName[c.Name] = i
		if c.New {
			t.Fatalf("on the first look nothing is new: %+v", c)
		}
	}
	arte := first.Channels[byName["arte HD"]]
	if arte.Provider != "ARD" || arte.Quality != "hd" || len(arte.Bouquets) != 0 {
		t.Fatalf("arte: %+v", arte)
	}
	rtl := first.Channels[byName["RTL Television"]]
	if len(rtl.Bouquets) != 1 || rtl.Bouquets[0] != "Free TV" {
		t.Fatalf("RTL is in the favourites: %+v", rtl)
	}
	if k1 := first.Channels[byName["kabel eins"]]; k1.Quality != "sd" {
		t.Fatalf("kabel eins is SD: %+v", k1)
	}

	// A channel scan brings a new one; the next look marks it.
	m.ScanChannel(webcontrol.Service{ServiceReference: "1:0:19:3001:441:1:C00000:0:0:0:", ServiceName: "Neu HD"})
	var second channelList
	e.json(t, "GET", "/api/v1/channels/all?refresh=1", "", nil, 200, &second)
	newOnes := 0
	for _, c := range second.Channels {
		if c.New {
			newOnes++
			if c.Name != "Neu HD" || c.Provider != "New" {
				t.Fatalf("new channel: %+v", c)
			}
		}
	}
	if newOnes != 1 {
		t.Fatalf("expected one new channel, got %d", newOnes)
	}
}

func TestChannels_CheckAndPicons(t *testing.T) {
	e := newEnv(t)
	var check struct {
		Issues []struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		} `json:"issues"`
	}
	e.json(t, "GET", "/api/v1/channels/check", "", nil, 200, &check)
	kinds := map[string]bool{}
	for _, i := range check.Issues {
		kinds[i.Kind] = true
	}
	// Off the box there are no picons at all.
	if !kinds["noPicon"] {
		t.Fatalf("check: %+v", check)
	}
	var picons struct {
		Total int `json:"total"`
	}
	e.json(t, "GET", "/api/v1/channels/picons", "", nil, 200, &picons)
	if picons.Total == 0 {
		t.Fatal("picons: no channels counted")
	}
	if resp, _ := e.do(t, "PUT", "/api/v1/channels/picons", `{"set":"nope"}`, nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown set: expected 404, got %d", resp.StatusCode)
	}
	e.json(t, "PUT", "/api/v1/channels/picons", `{"set":""}`, nil, 200, nil)
}

func TestChannels_AdminOnly(t *testing.T) {
	e := newEnv(t)
	_, viewer, _ := e.household(t)
	if resp, _ := e.do(t, "GET", "/api/v1/channels/bouquets", "", withProfile(viewer)); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer: expected 403, got %d", resp.StatusCode)
	}
	_, b := e.do(t, "GET", "/api/v1/navigation", "", withProfile(viewer))
	if strings.Contains(string(b), `"/channels"`) {
		t.Fatal("viewer navigation shows ChannelHub")
	}
}

func urlq(s string) string {
	return strings.NewReplacer("%", "%25", " ", "%20", `"`, "%22", "&", "%26", "+", "%2B", "#", "%23").Replace(s)
}

type entriesResp struct {
	Entries []struct {
		Ref    string `json:"ref"`
		Name   string `json:"name"`
		Marker bool   `json:"marker"`
	} `json:"entries"`
	Revision string `json:"revision"`
}

const freeTV = `1:7:1:0:0:0:0:0:0:0:FROM BOUQUET "userbouquet.favourites.tv" ORDER BY bouquet`

func (e *env) entries(t *testing.T, ref string) entriesResp {
	t.Helper()
	var r entriesResp
	e.json(t, "GET", "/api/v1/channels/bouquet?ref="+urlq(ref), "", nil, 200, &r)
	return r
}

func (e *env) planAndApply(t *testing.T, path, body string, wantApply int) (planResp, []byte) {
	t.Helper()
	var p planResp
	e.json(t, "POST", path, body, nil, 200, &p)
	resp, b := e.do(t, "POST", "/api/v1/plans/"+p.Plan.ID+"/apply", "", nil)
	if resp.StatusCode != wantApply {
		t.Fatalf("apply: expected %d, got %d: %s", wantApply, resp.StatusCode, b)
	}
	return p, b
}

func TestChannels_EditBouquetAsOnePlan(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	// Free TV is RTL, zdf_neo. Wanted: a heading, ZDF HD (new), zdf_neo
	// first, RTL renamed; nothing removed yet.
	draft := `{"ref":` + jsonStr(freeTV) + `,"kind":"tv","entries":[
		{"name":"Öffentlich-Rechtliche","marker":true},
		{"ref":"` + mock.TVZDF.ServiceReference + `","name":"ZDF HD"},
		{"ref":"` + mock.TVZDFNeo.ServiceReference + `","name":"zdf_neo HD"},
		{"ref":"` + mock.TVRTL.ServiceReference + `","name":"RTL"}]}`
	var p struct {
		Plan struct {
			Changes []struct {
				Type string `json:"type"`
			} `json:"changes"`
		} `json:"plan"`
	}
	e.json(t, "POST", "/api/v1/channels/bouquet/plan", draft, nil, 200, &p)
	types := map[string]int{}
	for _, c := range p.Plan.Changes {
		types[c.Type]++
	}
	if types["marker.add"] != 1 || types["channel.add"] != 1 || types["channel.rename"] != 1 || types["channel.move"] != 1 || types["channel.remove"] != 0 {
		t.Fatalf("preview: %+v", types)
	}
	e.planAndApply(t, "/api/v1/channels/bouquet/plan", draft, 200)
	got := e.entries(t, freeTV)
	names := []string{}
	for _, x := range got.Entries {
		names = append(names, x.Name)
	}
	if strings.Join(names, "|") != "Öffentlich-Rechtliche|ZDF HD|zdf_neo HD|RTL" || !got.Entries[0].Marker {
		t.Fatalf("after apply: %v", names)
	}

	// Now remove RTL and the heading — references as the box made them
	// (adding a name bakes it into the reference itself, so these aren't
	// mock.TVZDF/TVZDFNeo's own references any more).
	draft2 := `{"ref":` + jsonStr(freeTV) + `,"kind":"tv","entries":[
		{"ref":"` + got.Entries[1].Ref + `","name":"ZDF HD"},
		{"ref":"` + got.Entries[2].Ref + `","name":"zdf_neo HD"}]}`
	e.planAndApply(t, "/api/v1/channels/bouquet/plan", draft2, 200)
	if n := len(e.entries(t, freeTV).Entries); n != 2 {
		t.Fatalf("after removing: %d entries", n)
	}
	// The same draft again changes nothing.
	if resp, b := e.do(t, "POST", "/api/v1/channels/bouquet/plan", draft2, nil); resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "channels_unchanged") {
		t.Fatalf("unchanged: %d %s", resp.StatusCode, b)
	}
	// Both changes left a backup each.
	var backups struct {
		Backups []struct {
			Filename string `json:"filename"`
		} `json:"backups"`
	}
	e.json(t, "GET", "/api/v1/channels/backups", "", nil, 200, &backups)
	if len(backups.Backups) == 0 {
		t.Fatal("no backup recorded")
	}
}

func TestChannels_FailedStepRestoresTheBackup(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	before := e.entries(t, freeTV)
	m.FailEditor = "moveservice"
	draft := `{"ref":` + jsonStr(freeTV) + `,"kind":"tv","entries":[
		{"ref":"` + mock.TVArte.ServiceReference + `","name":"arte HD"},
		{"ref":"` + mock.TVZDFNeo.ServiceReference + `","name":"zdf_neo HD"},
		{"ref":"` + mock.TVRTL.ServiceReference + `","name":"RTL Television"}]}`
	_, b := e.planAndApply(t, "/api/v1/channels/bouquet/plan", draft, http.StatusConflict)
	if !strings.Contains(string(b), "channels_restored") || m.Restores != 1 {
		t.Fatalf("expected a restore: %s (restores %d)", b, m.Restores)
	}
	after := e.entries(t, freeTV)
	if len(after.Entries) != len(before.Entries) || after.Entries[0].Ref != before.Entries[0].Ref {
		t.Fatalf("the bouquet wasn't restored: %+v", after)
	}
}

func TestChannels_EditingNeedsTheBouquetEditor(t *testing.T) {
	m := mock.New()
	m.NoBouquetEditor = true
	e := newEnvWith(t, m)
	resp, b := e.do(t, "POST", "/api/v1/channels/bouquet/plan", `{"ref":`+jsonStr(freeTV)+`,"kind":"tv","entries":[]}`, nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "channels_no_editor") {
		t.Fatalf("no editor: %d %s", resp.StatusCode, b)
	}
}

func TestChannels_DraftValidation(t *testing.T) {
	e := newEnv(t)
	dup := `{"ref":` + jsonStr(freeTV) + `,"kind":"tv","entries":[
		{"ref":"` + mock.TVRTL.ServiceReference + `","name":"RTL"},{"ref":"` + mock.TVRTL.ServiceReference + `","name":"RTL"}]}`
	if resp, b := e.do(t, "POST", "/api/v1/channels/bouquet/plan", dup, nil); resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), "duplicate") {
		t.Fatalf("duplicate: %d %s", resp.StatusCode, b)
	}
}

func TestChannels_BouquetsAndRestore(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	e.planAndApply(t, "/api/v1/channels/bouquets/plan", `{"action":"create","kind":"tv","name":"Kinder"}`, 200)
	var list struct {
		Bouquets []struct {
			Ref  string `json:"ref"`
			Name string `json:"name"`
		} `json:"bouquets"`
	}
	e.json(t, "GET", "/api/v1/channels/bouquets", "", nil, 200, &list)
	// BouquetEditor appends " (TV)"/" (Radio)" to the name itself
	// (confirmed live 2026-10-09, webcontrol.BouquetDisplayName).
	var kids string
	for _, b := range list.Bouquets {
		if b.Name == "Kinder (TV)" {
			kids = b.Ref
		}
	}
	if kids == "" {
		t.Fatalf("created bouquet missing: %+v", list)
	}
	e.planAndApply(t, "/api/v1/channels/bouquets/plan", `{"action":"rename","kind":"tv","ref":`+jsonStr(kids)+`,"name":"Kids"}`, 200)
	e.planAndApply(t, "/api/v1/channels/bouquets/plan", `{"action":"delete","kind":"tv","ref":`+jsonStr(kids)+`}`, 200)
	e.json(t, "GET", "/api/v1/channels/bouquets", "", nil, 200, &list)
	if len(list.Bouquets) != 2 {
		t.Fatalf("after delete: %+v", list)
	}

	// The backup made before "create" still has no "Kinder"; the one before
	// "delete" has "Kids". Restoring that brings it back.
	var backups struct {
		Backups []struct {
			Filename string `json:"filename"`
			Summary  string `json:"summary"`
		} `json:"backups"`
	}
	e.json(t, "GET", "/api/v1/channels/backups", "", nil, 200, &backups)
	var beforeDelete string
	for _, b := range backups.Backups {
		if strings.HasPrefix(b.Summary, "Deleted") {
			beforeDelete = b.Filename
		}
	}
	if beforeDelete == "" {
		t.Fatalf("backups: %+v", backups)
	}
	e.planAndApply(t, "/api/v1/channels/backups/restore/plan", `{"filename":`+jsonStr(beforeDelete)+`}`, 200)
	e.json(t, "GET", "/api/v1/channels/bouquets", "", nil, 200, &list)
	if !strings.Contains(fmtBouquets(list.Bouquets), "Kids") {
		t.Fatalf("restore didn't bring Kids back: %+v", list)
	}
}

func jsonStr(s string) string { b, _ := json.Marshal(s); return string(b) }

func fmtBouquets(l []struct {
	Ref  string `json:"ref"`
	Name string `json:"name"`
}) string {
	var names []string
	for _, b := range l {
		names = append(names, b.Name)
	}
	return strings.Join(names, ",")
}

// C5: a profile's bouquets are prepared in the model (no interface sets
// them yet) and every everyday bouquet list goes through one filter.
func TestChannels_BouquetsPerProfileArePrepared(t *testing.T) {
	e := newEnv(t)
	admin, viewer, benID := e.household(t)
	ben, err := e.store.User(context.Background(), benID)
	if err != nil {
		t.Fatal(err)
	}
	ben.Bouquets = []string{freeTV}
	if err := e.store.UpdateUser(context.Background(), ben); err != nil {
		t.Fatal(err)
	}
	count := func(path, token string) int {
		var body struct {
			Bouquets []json.RawMessage `json:"bouquets"`
		}
		e.json(t, "GET", path, "", withProfile(token), 200, &body)
		return len(body.Bouquets)
	}
	if n := count("/api/v1/guide/bouquets", viewer); n != 1 {
		t.Fatalf("guide for Ben: %d bouquets", n)
	}
	if n := count("/api/v1/radio/bouquets", viewer); n != 0 {
		t.Fatalf("radio for Ben (no radio bouquet allowed, not even all stations): %d", n)
	}
	if n := count("/api/v1/radio/bouquets", admin); n < 2 {
		t.Fatalf("radio for the admin isn't filtered: %d", n)
	}
	// Changing Ben's PIN or name keeps the list.
	e.json(t, "PATCH", "/api/v1/profiles/"+itoa(benID), `{"name":"Benjamin"}`, withProfile(admin), 200, nil)
	if ben, _ = e.store.User(context.Background(), benID); len(ben.Bouquets) != 1 {
		t.Fatalf("the list got lost on update: %+v", ben.Bouquets)
	}
}

func TestChannels_SyncCopiesBouquetsFromAnotherBox(t *testing.T) {
	e := newEnv(t)
	living := mock.NewSecond()
	e.app.Boxes.Add(store.Box{ID: "living", Name: "living"}, boxes.Clients{WC: living, Series: srmock.New(), AutoTimer: atmock.New()}, false)

	if resp, b := e.do(t, "POST", "/api/v1/channels/sync/plan", `{"from":"main"}`, nil); resp.StatusCode != http.StatusConflict {
		t.Fatalf("same box: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do(t, "POST", "/api/v1/channels/sync/plan", `{"from":"nowhere"}`, nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown box: %d %s", resp.StatusCode, b)
	}

	type bouquetList struct {
		Bouquets []struct{ Ref, Name, Kind string } `json:"bouquets"`
	}
	type entries struct {
		Entries []struct{ Name string } `json:"entries"`
	}
	firstTV := func(query string) string {
		var l bouquetList
		e.json(t, "GET", "/api/v1/channels/bouquets"+query, "", nil, 200, &l)
		for _, b := range l.Bouquets {
			if b.Kind == "tv" {
				return b.Ref
			}
		}
		t.Fatal("no TV bouquet")
		return ""
	}
	names := func(ref string) string {
		var en entries
		e.json(t, "GET", "/api/v1/channels/bouquet?ref="+urlq(ref), "", nil, 200, &en)
		var out []string
		for _, x := range en.Entries {
			out = append(out, x.Name)
		}
		return strings.Join(out, "|")
	}
	mainTV := firstTV("")
	before := names(mainTV)

	var pl struct {
		Plan     struct{ ID string } `json:"plan"`
		Bouquets []struct {
			Name, Action string
			Channels     int
			Missing      []string
		} `json:"bouquets"`
	}
	e.json(t, "POST", "/api/v1/channels/sync/plan", syncBody(firstTV("?box=living")), nil, 200, &pl)
	if len(pl.Bouquets) != 1 || pl.Bouquets[0].Action == "unchanged" {
		t.Fatalf("preview: %+v", pl)
	}
	if !strings.Contains(strings.Join(pl.Bouquets[0].Missing, ","), "ProSieben HD") {
		t.Fatalf("a channel the first box doesn't know must be listed: %+v", pl.Bouquets[0])
	}
	if names(mainTV) != before {
		t.Fatal("the preview changed the bouquet")
	}

	e.json(t, "POST", "/api/v1/plans/"+pl.Plan.ID+"/apply", "", nil, 200, nil)
	after := names(mainTV)
	if after == before || !strings.Contains(after, "ZDF") || strings.Contains(after, "ProSieben") {
		t.Fatalf("after the copy: %q (was %q)", after, before)
	}
	// Copying again changes nothing.
	if resp, b := e.do(t, "POST", "/api/v1/channels/sync/plan", syncBody(firstTV("?box=living")), nil); resp.StatusCode != http.StatusConflict {
		t.Fatalf("second copy should be a no-op: %d %s", resp.StatusCode, b)
	}
}

func syncBody(refs ...string) string {
	b, _ := json.Marshal(map[string]any{"from": "living", "bouquets": refs})
	return string(b)
}

func TestChannels_SyncCreatesAMissingBouquet(t *testing.T) {
	e := newEnv(t)
	living := mock.NewSecond()
	living.NoBouquetEditor = false
	e.app.Boxes.Add(store.Box{ID: "living", Name: "living"}, boxes.Clients{WC: living, Series: srmock.New(), AutoTimer: atmock.New()}, false)

	// A bouquet only the first box has.
	var mk struct {
		Plan struct{ ID string } `json:"plan"`
	}
	e.json(t, "POST", "/api/v1/channels/bouquets/plan", `{"action":"create","kind":"tv","name":"Kinder"}`, nil, 200, &mk)
	e.json(t, "POST", "/api/v1/plans/"+mk.Plan.ID+"/apply", "", nil, 200, nil)

	var src struct {
		Bouquets []struct{ Ref, Name, Kind string } `json:"bouquets"`
	}
	e.json(t, "GET", "/api/v1/channels/bouquets", "", nil, 200, &src)
	var refs []string
	for _, b := range src.Bouquets {
		refs = append(refs, b.Ref)
	}
	body, _ := json.Marshal(map[string]any{"from": "main", "bouquets": refs})
	var pl struct {
		Plan     struct{ ID string }                   `json:"plan"`
		Bouquets []struct{ Name, Kind, Action string } `json:"bouquets"`
	}
	e.json(t, "POST", "/api/v1/channels/sync/plan?box=living", string(body), nil, 200, &pl)
	created := 0
	for _, b := range pl.Bouquets {
		if b.Action == "create" {
			created++
		}
	}
	if created != 1 {
		t.Fatalf("exactly one bouquet is new to the second box: %+v", pl.Bouquets)
	}
	e.json(t, "POST", "/api/v1/plans/"+pl.Plan.ID+"/apply?box=living", "", nil, 200, nil)
	var again struct {
		Bouquets []struct{ Name, Kind string } `json:"bouquets"`
	}
	e.json(t, "GET", "/api/v1/channels/bouquets?box=living", "", nil, 200, &again)
	found := false
	for _, b := range again.Bouquets {
		found = found || strings.HasPrefix(b.Name, "Kinder")
	}
	if !found {
		t.Fatalf("the new bouquet should exist on the second box: %+v", again.Bouquets)
	}
}

func TestRadio_TextIsReadFromTheStream(t *testing.T) {
	m := mock.New()
	m.StreamFile = "../radiotext/testdata/dlf-kultur.ts"
	e := newEnvWith(t, m)
	var out struct{ Ref, Text string }
	e.json(t, "GET", "/api/v1/radio/text?ref="+urlq("1:0:2:2BB6:3F3:1:C00000:0:0:0:"), "", nil, 200, &out)
	if !strings.HasPrefix(out.Text, "Proms London: Mahlers 9.") {
		t.Fatalf("radio text: %+v", out)
	}
	if resp, b := e.do(t, "GET", "/api/v1/radio/text?ref=4097:0:0:0:0:0:0:0:0:0:/etc/passwd", "", nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("a file reference must be refused: %d %s", resp.StatusCode, b)
	}
	m.StreamFile = ""
	if resp, b := e.do(t, "GET", "/api/v1/radio/text?ref="+urlq("1:0:2:2BB7:3F3:1:C00000:0:0:0:"), "", nil); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("without a stream: %d %s", resp.StatusCode, b)
	}
}

// F4b: a bouquet a feed carries says so in the list, and renaming or
// deleting it warns in the preview (docs/archive/PLAN_FEEDS.md).
func TestChannels_BouquetUsedByFeed(t *testing.T) {
	e := newEnv(t)
	e.newFeed(t, `{"name":"Shield","boxes":[{"box":"main","bouquets":[`+jsonStr(freeTV)+`]}]}`)
	var list struct {
		Bouquets []struct {
			Ref   string   `json:"ref"`
			Feeds []string `json:"feeds"`
		} `json:"bouquets"`
	}
	e.json(t, "GET", "/api/v1/channels/bouquets", "", nil, 200, &list)
	var used, unused int
	for _, b := range list.Bouquets {
		if b.Ref == freeTV {
			if len(b.Feeds) != 1 || b.Feeds[0] != "Shield" {
				t.Fatalf("freeTV feeds: %+v", b.Feeds)
			}
			used++
		} else if len(b.Feeds) > 0 {
			unused++
		}
	}
	if used != 1 || unused != 0 {
		t.Fatalf("list: %+v", list)
	}
	for _, body := range []string{
		`{"action":"rename","kind":"tv","ref":` + jsonStr(freeTV) + `,"name":"Free"}`,
		`{"action":"delete","kind":"tv","ref":` + jsonStr(freeTV) + `}`,
	} {
		var p struct {
			Plan struct {
				Warnings []struct {
					Code   string         `json:"code"`
					Params map[string]any `json:"params"`
				} `json:"warnings"`
			} `json:"plan"`
		}
		e.json(t, "POST", "/api/v1/channels/bouquets/plan", body, nil, 200, &p)
		if len(p.Plan.Warnings) != 1 || p.Plan.Warnings[0].Code != "channels.bouquetInFeed" || p.Plan.Warnings[0].Params["feeds"] != "Shield" {
			t.Fatalf("%s: %+v", body, p.Plan.Warnings)
		}
	}
	// A feed with every bouquet is named in the warning, not on each card.
	e.newFeed(t, `{"name":"Everything","boxes":[{"box":"main"}]}`)
	e.json(t, "GET", "/api/v1/channels/bouquets", "", nil, 200, &list)
	for _, b := range list.Bouquets {
		if b.Ref == freeTV && len(b.Feeds) != 1 {
			t.Fatalf("all-feed named on a card: %+v", b.Feeds)
		}
	}
	// Creating one warns of nothing.
	var c struct {
		Plan struct {
			Warnings []any `json:"warnings"`
		} `json:"plan"`
	}
	e.json(t, "POST", "/api/v1/channels/bouquets/plan", `{"action":"create","kind":"tv","name":"Neu"}`, nil, 200, &c)
	if len(c.Plan.Warnings) != 0 {
		t.Fatalf("create warned: %+v", c.Plan.Warnings)
	}
}

// Q5: a bouquet plan names a clash and refuses what cannot be right: a second
// bouquet with an existing name is warned about, a rename to the same name
// changes nothing, and a TV bouquet cannot be renamed or deleted "as radio".
func TestChannels_BouquetPlansRefuseWrongKindAndWarnOnSameName(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	var list struct {
		Bouquets []struct {
			Ref  string `json:"ref"`
			Name string `json:"name"`
			Kind string `json:"kind"`
		} `json:"bouquets"`
	}
	e.json(t, "GET", "/api/v1/channels/bouquets", "", nil, 200, &list)
	var tv, radio string
	var tvName string
	for _, b := range list.Bouquets {
		if b.Kind == "tv" && tv == "" {
			tv, tvName = b.Ref, b.Name
		}
		if b.Kind == "radio" && radio == "" {
			radio = b.Ref
		}
	}
	type warned struct {
		Plan struct {
			Warnings []struct {
				Code   string         `json:"code"`
				Params map[string]any `json:"params"`
			} `json:"warnings"`
		} `json:"plan"`
	}
	// The same name as another TV bouquet: allowed, with a warning.
	var w warned
	e.json(t, "POST", "/api/v1/channels/bouquets/plan", `{"action":"create","kind":"radio","name":"Brand new"}`, nil, 200, &w)
	if len(w.Plan.Warnings) != 0 {
		t.Fatalf("a new name was warned about: %+v", w.Plan.Warnings)
	}
	e.planAndApply(t, "/api/v1/channels/bouquets/plan", `{"action":"create","kind":"tv","name":"Twice"}`, 200)
	w = warned{}
	e.json(t, "POST", "/api/v1/channels/bouquets/plan", `{"action":"create","kind":"tv","name":"Twice"}`, nil, 200, &w)
	if len(w.Plan.Warnings) != 1 || w.Plan.Warnings[0].Code != "channels.bouquetExists" || w.Plan.Warnings[0].Params["name"] != "Twice (TV)" {
		t.Fatalf("same name: %+v", w.Plan.Warnings)
	}
	// A TV bouquet of another kind's name is not a clash.
	w = warned{}
	e.json(t, "POST", "/api/v1/channels/bouquets/plan", `{"action":"create","kind":"radio","name":"Twice"}`, nil, 200, &w)
	if len(w.Plan.Warnings) != 0 {
		t.Fatalf("other kind warned: %+v", w.Plan.Warnings)
	}
	// Renaming to the name it has: nothing to do.
	if resp, b := e.do(t, "POST", "/api/v1/channels/bouquets/plan", `{"action":"rename","kind":"tv","ref":`+jsonStr(tv)+`,"name":`+jsonStr(tvName)+`}`, nil); resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "channels_unchanged") {
		t.Fatalf("rename to itself: %d %s", resp.StatusCode, b)
	}
	// Renaming or deleting with the wrong kind.
	for _, body := range []string{
		`{"action":"rename","kind":"radio","ref":` + jsonStr(tv) + `,"name":"Other"}`,
		`{"action":"delete","kind":"radio","ref":` + jsonStr(tv) + `}`,
		`{"action":"delete","kind":"tv","ref":` + jsonStr(radio) + `}`,
	} {
		if resp, b := e.do(t, "POST", "/api/v1/channels/bouquets/plan", body, nil); resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), `"kind"`) {
			t.Fatalf("%s: %d %s", body, resp.StatusCode, b)
		}
	}
}

// createBouquet makes a TV bouquet through the plan route and returns its reference.
func (e *env) createBouquet(t *testing.T, name string) string {
	t.Helper()
	e.planAndApply(t, "/api/v1/channels/bouquets/plan", `{"action":"create","kind":"tv","name":`+jsonStr(name)+`}`, 200)
	var list struct {
		Bouquets []struct{ Ref, Name string } `json:"bouquets"`
	}
	e.json(t, "GET", "/api/v1/channels/bouquets", "", nil, 200, &list)
	for _, b := range list.Bouquets {
		if b.Name == name+" (TV)" {
			return b.Ref
		}
	}
	t.Fatalf("bouquet %q not created: %+v", name, list)
	return ""
}

func (e *env) backupCount(t *testing.T) int {
	t.Helper()
	var b struct {
		Backups []struct{} `json:"backups"`
	}
	e.json(t, "GET", "/api/v1/channels/backups", "", nil, 200, &b)
	return len(b.Backups)
}

func names(r entriesResp) string {
	var out []string
	for _, x := range r.Entries {
		out = append(out, x.Name)
	}
	return strings.Join(out, "|")
}

// C2: a draft over two bouquets is one plan with one backup.
func TestChannels_MoveBetweenBouquetsIsOnePlanWithOneBackup(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	kids := e.createBouquet(t, "Kids")
	before := e.entries(t, freeTV)
	rtl := before.Entries[0]
	backups := e.backupCount(t)

	// Move RTL from Free TV to Kids; copy zdf_neo, which stays.
	draft := `{"bouquets":[
		{"ref":` + jsonStr(freeTV) + `,"kind":"tv","entries":[{"ref":"` + before.Entries[1].Ref + `","name":"` + before.Entries[1].Name + `"}]},
		{"ref":` + jsonStr(kids) + `,"kind":"tv","entries":[{"ref":"` + rtl.Ref + `","name":"` + rtl.Name + `"},{"ref":"` + before.Entries[1].Ref + `","name":"` + before.Entries[1].Name + `"}]}]}`
	var p struct {
		Plan struct {
			Changes []struct {
				Type   string
				Before struct{ Bouquet string }
				After  struct{ Bouquet string }
			} `json:"changes"`
		} `json:"plan"`
	}
	e.json(t, "POST", "/api/v1/channels/bouquets/draft/plan", draft, nil, 200, &p)
	got := map[string]string{}
	for _, c := range p.Plan.Changes {
		got[c.Type] += c.Before.Bouquet + c.After.Bouquet + ";"
	}
	if !strings.Contains(got["channel.remove"], "Free TV") || !strings.Contains(got["channel.add"], "Kinder") && !strings.Contains(got["channel.add"], "Kids") {
		t.Fatalf("each line must say its bouquet: %v", got)
	}
	e.planAndApply(t, "/api/v1/channels/bouquets/draft/plan", draft, 200)
	if n := e.backupCount(t) - backups; n != 1 {
		t.Fatalf("one plan, one backup; got %d", n)
	}
	if free, k := names(e.entries(t, freeTV)), names(e.entries(t, kids)); free != before.Entries[1].Name || !strings.Contains(k, rtl.Name) || !strings.Contains(k, before.Entries[1].Name) {
		t.Fatalf("after: free=%q kids=%q", free, k)
	}
}

func TestChannels_FailingSecondWriteRestoresBothBouquets(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	kids := e.createBouquet(t, "Kids")
	before := e.entries(t, freeTV)
	rtl := before.Entries[0]
	// The add to Kids works, the removal from Free TV does not.
	m.FailEditor = "removeservice"
	draft := `{"bouquets":[
		{"ref":` + jsonStr(kids) + `,"kind":"tv","entries":[{"ref":"` + rtl.Ref + `","name":"` + rtl.Name + `"}]},
		{"ref":` + jsonStr(freeTV) + `,"kind":"tv","entries":[{"ref":"` + before.Entries[1].Ref + `","name":"` + before.Entries[1].Name + `"}]}]}`
	_, b := e.planAndApply(t, "/api/v1/channels/bouquets/draft/plan", draft, http.StatusConflict)
	if !strings.Contains(string(b), "channels_restored") || m.Restores != 1 {
		t.Fatalf("expected a restore: %s (restores %d)", b, m.Restores)
	}
	if n := len(e.entries(t, kids).Entries); n != 0 {
		t.Fatalf("Kids must be empty again, has %d", n)
	}
	if names(e.entries(t, freeTV)) != names(before) {
		t.Fatalf("Free TV changed: %s", names(e.entries(t, freeTV)))
	}
}

func TestChannels_DraftsRefuseTheSameBouquetTwiceAndNone(t *testing.T) {
	e := newEnv(t)
	one := `{"ref":` + jsonStr(freeTV) + `,"kind":"tv","entries":[]}`
	if resp, b := e.do(t, "POST", "/api/v1/channels/bouquets/draft/plan", `{"bouquets":[`+one+`,`+one+`]}`, nil); resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), "bouquets.1.ref") {
		t.Fatalf("twice: %d %s", resp.StatusCode, b)
	}
	if resp, _ := e.do(t, "POST", "/api/v1/channels/bouquets/draft/plan", `{"bouquets":[]}`, nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("none: %d", resp.StatusCode)
	}
}

// An address with "?url=" and a percent-encoded address inside (the Vavoo
// proxy's) added to a bouquet by a draft.
func TestChannels_DraftAddsAVavooStyleAddress(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	ref := "4097:0:1:0:0:0:0:0:0:0:http%3a//127.0.0.1%3a4323/vavoo?url=https%253A%252F%252Fvavoo.to%252Fvavoo-iptv%252Fplay%252Ftest123"
	draft := `{"ref":` + jsonStr(freeTV) + `,"kind":"tv","entries":[
		{"ref":"` + mock.TVRTL.ServiceReference + `","name":"RTL"},
		{"ref":"` + mock.TVZDFNeo.ServiceReference + `","name":"zdf_neo"},
		{"ref":` + jsonStr(ref) + `,"name":"ATV"}]}`
	e.planAndApply(t, "/api/v1/channels/bouquet/plan", draft, 200)
}
