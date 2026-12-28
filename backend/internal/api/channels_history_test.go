package api_test

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// B6: the history of changes (the backups) says which file is still on the
// box. They sit in /tmp, a RAM file system on a Dreambox, so a restart takes
// them all; restoring one that is gone is refused before anything is planned.

type backupList struct {
	Backups []struct {
		Filename  string `json:"filename"`
		Summary   string `json:"summary"`
		Available *bool  `json:"available"`
		HasCopy   bool   `json:"hasCopy"`
	} `json:"backups"`
	Dir string `json:"dir"`
}

func urlQ(s string) string { return url.QueryEscape(s) }

func makeOneChange(t *testing.T, e *env) {
	t.Helper()
	e.createBouquet(t, "History")
}

func TestChannelsHistory_BackupsSayWhetherTheFileIsStillThere(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	makeOneChange(t, e)
	var l backupList
	e.json(t, "GET", "/api/v1/channels/backups", "", nil, 200, &l)
	if len(l.Backups) == 0 || l.Backups[0].Available == nil || !*l.Backups[0].Available || l.Dir != "/tmp" {
		t.Fatalf("before a restart: %+v", l)
	}
	m.Reboot()
	e.json(t, "GET", "/api/v1/channels/backups", "", nil, 200, &l)
	for _, b := range l.Backups {
		if b.Available == nil || *b.Available {
			t.Fatalf("after a restart %s should be gone: %+v", b.Filename, l)
		}
	}
}

// R4: DreamHub keeps its own copy of the bouquet list at every change, so a
// restore works after the box restarted and lost the tar in /tmp, and the
// preview says what moves.
func TestChannelsHistory_RestoreWorksAfterTheBoxRestarted(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	before := e.entries(t, freeTV)
	if len(before.Entries) < 2 {
		t.Fatalf("mock bouquet: %+v", before)
	}
	// Swap the two channels: one change, one backup, one copy.
	draft := `{"ref":` + jsonStr(freeTV) + `,"kind":"tv","entries":[
		{"ref":` + jsonStr(before.Entries[1].Ref) + `,"name":` + jsonStr(before.Entries[1].Name) + `},
		{"ref":` + jsonStr(before.Entries[0].Ref) + `,"name":` + jsonStr(before.Entries[0].Name) + `}]}`
	e.planAndApply(t, "/api/v1/channels/bouquet/plan", draft, 200)
	var l backupList
	e.json(t, "GET", "/api/v1/channels/backups", "", nil, 200, &l)
	if len(l.Backups) == 0 || !l.Backups[0].HasCopy || !strings.Contains(l.Backups[0].Summary, "moved") {
		t.Fatalf("the change should carry a copy and a note in words: %+v", l)
	}
	name := l.Backups[0].Filename
	m.Reboot() // the box's tars are gone now
	var p planResp
	e.json(t, "POST", "/api/v1/channels/backups/restore/plan", `{"filename":`+jsonStr(name)+`}`, nil, 200, &p)
	moves := 0
	for _, c := range p.Plan.Changes {
		if c.Type == "channel.move" {
			moves++
		}
	}
	if moves == 0 {
		t.Fatalf("the preview should list the move: %+v", p.Plan.Changes)
	}
	if resp, b := e.do(t, "POST", "/api/v1/plans/"+p.Plan.ID+"/apply", "", nil); resp.StatusCode != 200 {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	after := e.entries(t, freeTV)
	for i := range before.Entries {
		if after.Entries[i].Ref != before.Entries[i].Ref {
			t.Fatalf("not back as it was: %+v vs %+v", after.Entries, before.Entries)
		}
	}
}

// Only the newest ten changes keep their copy.
func TestChannelsHistory_OnlyTheNewestTenKeepACopy(t *testing.T) {
	e := newEnvWith(t, mock.New())
	for i := 0; i < 12; i++ {
		e.createBouquet(t, "Copy "+strconv.Itoa(i))
	}
	var l backupList
	e.json(t, "GET", "/api/v1/channels/backups", "", nil, 200, &l)
	with := 0
	for i, b := range l.Backups {
		if b.HasCopy {
			with++
			if i >= 10 {
				t.Fatalf("an old change kept its copy: %d", i)
			}
		}
	}
	if with != 10 {
		t.Fatalf("copies: %d, want 10", with)
	}
}

// A box that cannot list /tmp: nothing is claimed, and a restore is tried.
func TestChannelsHistory_UnknownAvailabilityIsNotClaimed(t *testing.T) {
	m := mock.New()
	m.NoFileListing = true
	e := newEnvWith(t, m)
	makeOneChange(t, e)
	var l backupList
	e.json(t, "GET", "/api/v1/channels/backups", "", nil, 200, &l)
	if len(l.Backups) == 0 || l.Backups[0].Available != nil {
		t.Fatalf("availability should be unknown: %+v", l)
	}
	e.planAndApply(t, "/api/v1/channels/backups/restore/plan", `{"filename":`+jsonStr(l.Backups[0].Filename)+`}`, 200)
}

// B6: the expert table.

type tableResp struct {
	Rows []struct {
		Number    int    `json:"number"`
		Name      string `json:"name"`
		Type      int    `json:"type"`
		Origin    string `json:"origin"`
		Guide     string `json:"guide"`
		GuideName string `json:"guideName"`
		Stream    string `json:"stream"`
		Reference string `json:"reference"`
	} `json:"rows"`
}

// B11: the satellites tab.

type satRows struct {
	Found     bool   `json:"found"`
	Source    string `json:"source"`
	Satellite []struct {
		Key          string `json:"key"`
		Name         string `json:"name"`
		Transponders int    `json:"transponders"`
		Services     int    `json:"services"`
		InUse        bool   `json:"inUse"`
	} `json:"satellites"`
}

func TestChannelsSatellites_InUseFirstThenByPosition(t *testing.T) {
	e := newEnvWith(t, mock.New())
	var got satRows
	e.json(t, "GET", "/api/v1/channels/satellites", "", nil, 200, &got)
	if !got.Found || got.Source != "/etc/tuxbox/satellites.xml" || len(got.Satellite) != 3 {
		t.Fatalf("satellites: %+v", got)
	}
	first := got.Satellite[0]
	if first.Key != "192" || !first.InUse || first.Services == 0 || first.Transponders != 1 {
		t.Fatalf("in use first: %+v", got.Satellite)
	}
	// the rest by position, west first
	if got.Satellite[1].Key != "-8" || got.Satellite[2].Key != "130" || got.Satellite[1].InUse {
		t.Fatalf("order: %+v", got.Satellite)
	}
}

func TestChannelsSatellites_TranspondersOfOne(t *testing.T) {
	e := newEnvWith(t, mock.New())
	var got struct {
		Name         string `json:"name"`
		Transponders []struct {
			Frequency    int    `json:"frequency"`
			SymbolRate   int    `json:"symbolRate"`
			Polarization string `json:"polarization"`
			System       string `json:"system"`
		} `json:"transponders"`
	}
	e.json(t, "GET", "/api/v1/channels/satellites/192/transponders", "", nil, 200, &got)
	if len(got.Transponders) != 1 {
		t.Fatalf("transponders: %+v", got)
	}
	if x := got.Transponders[0]; x.Frequency != 12663 || x.SymbolRate != 22000 || x.Polarization != "H" || x.System != "DVB-S" {
		t.Fatalf("units: %+v", x)
	}
	if resp, _ := e.do(t, "GET", "/api/v1/channels/satellites/77/transponders", "", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown satellite: %d", resp.StatusCode)
	}
}

// enigma2 reads its own copy first, so does the tab; an older file writes the
// west as 3600 minus the value and a satellite the box has services on but the
// file does not list is still shown, without a name.
func TestChannelsSatellites_OwnFileFirstOldWestSpellingUnlisted(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	xml := `<satellites><sat name="Eutelsat 5 West A" position="3550"><transponder frequency="11000000" symbol_rate="27500000" polarization="1" system="1" modulation="2" fec_inner="2"/></sat></satellites>`
	if err := m.WriteBoxFile(context.Background(), "/etc/enigma2/satellites.xml", []byte(xml)); err != nil {
		t.Fatal(err)
	}
	var got satRows
	e.json(t, "GET", "/api/v1/channels/satellites", "", nil, 200, &got)
	if got.Source != "/etc/enigma2/satellites.xml" {
		t.Fatalf("source: %q", got.Source)
	}
	var west, astra bool
	for _, s := range got.Satellite {
		west = west || s.Key == "-50" && s.Name == "Eutelsat 5 West A" && !s.InUse
		astra = astra || s.Key == "192" && s.Name == "" && s.InUse
	}
	if !west || !astra {
		t.Fatalf("satellites: %+v", got.Satellite)
	}
	var tp struct {
		Transponders []struct{ Polarization, System, Modulation, FEC string }
	}
	e.json(t, "GET", "/api/v1/channels/satellites/-50/transponders", "", nil, 200, &tp)
	if x := tp.Transponders[0]; x.Polarization != "V" || x.System != "DVB-S2" || x.Modulation != "8PSK" || x.FEC != "2/3" {
		t.Fatalf("decoded: %+v", x)
	}
}

func TestChannelsSatellites_NoFileNoList(t *testing.T) {
	m := mock.New()
	m.NoBoxFiles = true
	e := newEnvWith(t, m)
	var got satRows
	e.json(t, "GET", "/api/v1/channels/satellites", "", nil, 200, &got)
	if got.Found || got.Source != "" {
		t.Fatalf("no file: %+v", got)
	}
}

// F-026: the whole-list restore replaces every bouquet, so a bouquet made
// after the preview must stop the apply (a fresh preview is needed).
func TestChannelsHistory_WholeListRestoreRefusesWhenTheListChangedAfterThePreview(t *testing.T) {
	e := newEnvWith(t, mock.New())
	e.createBouquet(t, "First change")
	var l backupList
	e.json(t, "GET", "/api/v1/channels/backups", "", nil, 200, &l)
	var p planResp
	e.json(t, "POST", "/api/v1/channels/backups/restore/plan", `{"filename":`+jsonStr(l.Backups[0].Filename)+`}`, nil, 200, &p)
	if p.Plan.Changes[0].Type != "channels.restore" {
		t.Fatalf("expected the whole-list restore: %+v", p.Plan.Changes)
	}
	later := e.createBouquet(t, "After preview")
	e.json(t, "POST", "/api/v1/plans/"+p.Plan.ID+"/apply", "", nil, 409, nil)
	var got struct{ Bouquets []struct{ Ref string } }
	e.json(t, "GET", "/api/v1/channels/bouquets", "", nil, 200, &got)
	found := false
	for _, b := range got.Bouquets {
		found = found || b.Ref == later
	}
	if !found {
		t.Fatal("the bouquet made after the preview was erased")
	}
}

// F-034: a draft carries the revision of the bouquet it started from; one made
// from an older read is refused instead of undoing what changed meanwhile.
func TestChannelsDraft_AnOlderDraftIsRefusedAndOneWithoutBaseStillWorks(t *testing.T) {
	e := newEnvWith(t, mock.New())
	old := e.entries(t, freeTV)
	if len(old.Entries) < 2 || old.Revision == "" {
		t.Fatalf("mock bouquet: %+v", old)
	}
	draft := func(base string, second string) string {
		b := `"base":` + jsonStr(base) + `,`
		if base == "" {
			b = ""
		}
		return `{` + b + `"ref":` + jsonStr(freeTV) + `,"kind":"tv","entries":[
			{"ref":` + jsonStr(old.Entries[0].Ref) + `,"name":"First renamed"},
			{"ref":` + jsonStr(old.Entries[1].Ref) + `,"name":` + jsonStr(second) + `}]}`
	}
	// Another session renames the second channel and confirms.
	e.planAndApply(t, "/api/v1/channels/bouquet/plan", `{"ref":`+jsonStr(freeTV)+`,"kind":"tv","entries":[
		{"ref":`+jsonStr(old.Entries[0].Ref)+`,"name":`+jsonStr(old.Entries[0].Name)+`},
		{"ref":`+jsonStr(old.Entries[1].Ref)+`,"name":"Second renamed"}]}`, 200)
	e.json(t, "POST", "/api/v1/channels/bouquet/plan", draft(old.Revision, old.Entries[1].Name), nil, 409, nil)
	now := e.entries(t, freeTV)
	e.json(t, "POST", "/api/v1/channels/bouquet/plan", draft(now.Revision, "Second renamed"), nil, 200, nil)
	e.json(t, "POST", "/api/v1/channels/bouquet/plan", draft("", "Second renamed"), nil, 200, nil)
}
