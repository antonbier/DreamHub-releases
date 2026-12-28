package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// B4 and B5: export, import and tidy up.

const (
	streamLogin = `4097:0:1:0:0:0:0:0:0:0:http%3a//tv.example/get.php?username=me&password=hunter2`
	importPath  = "/api/v1/channels/bouquets/import/plan?"
)

type exported struct {
	Filename, Content, Format                           string
	Entries, Headings, Left, Streams, Masked, Unchecked int
	Full                                                bool
}

func (e *env) export(t *testing.T, bouquet, format string, full bool) exported {
	t.Helper()
	var x exported
	body := `{"bouquet":` + jsonStr(bouquet) + `,"format":"` + format + `","full":` + map[bool]string{true: "true", false: "false"}[full] + `}`
	e.json(t, "POST", "/api/v1/channels/bouquets/export", body, nil, 200, &x)
	return x
}

type importAnswer struct {
	Plan   struct{ ID string } `json:"plan"`
	Counts struct {
		Total, New, Already, Unknown, Invalid, Twice, Headings, Masked, Streams int
	} `json:"counts"`
	Skipped []struct{ Name, Reason string } `json:"skipped"`
}

func (e *env) importPlan(t *testing.T, query, file string, want int) (importAnswer, []byte) {
	t.Helper()
	resp, b := e.do(t, "POST", importPath+query, file, nil)
	if resp.StatusCode != want {
		t.Fatalf("import plan (%s): %d %s", query, resp.StatusCode, b)
	}
	var a importAnswer
	if want == 200 {
		e.json(t, "POST", importPath+query, file, nil, 200, &a)
	}
	return a, b
}

func (e *env) applyPlan2(t *testing.T, id string, want int) []byte {
	t.Helper()
	resp, b := e.do(t, "POST", "/api/v1/plans/"+id+"/apply", "", nil)
	if resp.StatusCode != want {
		t.Fatalf("apply: %d (want %d) %s", resp.StatusCode, want, b)
	}
	return b
}

// transferBouquet holds a heading, a stream with a login, one with a login in its query, and a tuner channel.
func transferBouquet(t *testing.T, e *env, name string) string {
	t.Helper()
	ref := e.createBouquet(t, name)
	d := `{"ref":` + jsonStr(ref) + `,"kind":"tv","entries":[
		{"name":"Cameras","marker":true},
		{"ref":` + jsonStr(streamCam) + `,"name":"Cam"},
		{"ref":` + jsonStr(streamLogin) + `,"name":"Login"},
		{"ref":` + jsonStr(entryZDF) + `,"name":"ZDF HD"}]}`
	e.planAndApply(t, "/api/v1/channels/bouquet/plan", d, 200)
	return ref
}

func TestChannels_ExportMasksLoginsByDefault(t *testing.T) {
	e := newEnvWith(t, mock.New())
	bq := transferBouquet(t, e, "Mine")
	for _, format := range []string{"bouquet", "m3u", "csv"} {
		x := e.export(t, bq, format, false)
		for _, leak := range []string{"secret", "hunter2", "me&"} {
			if strings.Contains(x.Content, leak) {
				t.Errorf("%s: the masked export holds %q:\n%s", format, leak, x.Content)
			}
		}
		if !strings.Contains(x.Content, "PASS@cam.example") || !strings.Contains(x.Content, "username=USER") || !strings.Contains(x.Content, "password=PASS") {
			t.Errorf("%s: the placeholders are missing:\n%s", format, x.Content)
		}
		if x.Masked != 2 || x.Streams != 2 || x.Full {
			t.Errorf("%s: %+v", format, x)
		}
		if x.Filename == "" {
			t.Errorf("%s: no file name", format)
		}
		full := e.export(t, bq, format, true)
		if !strings.Contains(full.Content, "user%3asecret@cam.example") && !strings.Contains(full.Content, "user:secret@cam.example") || !strings.Contains(full.Content, "hunter2") || !full.Full || full.Masked != 0 {
			t.Errorf("%s: the full export keeps the logins:\n%s", format, full.Content)
		}
	}
	// A tuner channel has no address: the M3U cannot carry it and says so; the bouquet file and the table do.
	if m := e.export(t, bq, "m3u", false); m.Left != 1 || m.Entries != 2 {
		t.Errorf("m3u: %+v", m)
	}
	if b := e.export(t, bq, "bouquet", false); b.Entries != 3 || b.Headings != 1 || !strings.HasPrefix(b.Content, "#NAME Mine (TV)") || !strings.Contains(b.Content, "#SERVICE "+entryZDF+"\n") {
		t.Errorf("bouquet file: %+v\n%s", b, b.Content)
	}
}

func TestChannels_ExportRefusals(t *testing.T) {
	e := newEnvWith(t, mock.New())
	bq := transferBouquet(t, e, "Mine")
	for _, body := range []string{
		`{"bouquet":` + jsonStr(bq) + `,"format":"xspf"}`,
		`{"bouquet":"nope","format":"m3u"}`,
		`{"format":"m3u"}`,
	} {
		if resp, b := e.do(t, "POST", "/api/v1/channels/bouquets/export", body, nil); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, resp.StatusCode, b)
		}
	}
}

// The bouquet file, M3U and CSV each carry a bouquet to a new bouquet and back.
func TestChannels_ExportThenImportIsTheSameBouquet(t *testing.T) {
	for _, format := range []string{"bouquet", "m3u", "csv"} {
		t.Run(format, func(t *testing.T) {
			e := newEnvWith(t, mock.New())
			bq := transferBouquet(t, e, "Mine")
			x := e.export(t, bq, format, true)
			q := "newName=Copy&kind=tv"
			if format == "m3u" {
				q += "&headings=1"
			}
			a, _ := e.importPlan(t, q, x.Content, 200)
			before := e.entries(t, bq)
			e.applyPlan2(t, a.Plan.ID, 200)
			var copyRef string
			var list struct {
				Bouquets []struct{ Ref, Name string } `json:"bouquets"`
			}
			e.json(t, "GET", "/api/v1/channels/bouquets", "", nil, 200, &list)
			for _, b := range list.Bouquets {
				if b.Name == "Copy (TV)" {
					copyRef = b.Ref
				}
			}
			if copyRef == "" {
				t.Fatalf("the new bouquet is missing: %+v", list)
			}
			got := e.entries(t, copyRef)
			if format == "m3u" { // the M3U has no tuner channel
				before.Entries = before.Entries[:3]
			}
			if names(got) != names(before) || len(got.Entries) != len(before.Entries) {
				t.Fatalf("copy %q, original %q", names(got), names(before))
			}
			for i := range got.Entries {
				if got.Entries[i].Marker != before.Entries[i].Marker {
					t.Errorf("entry %d: heading %v, was %v", i, got.Entries[i].Marker, before.Entries[i].Marker)
				}
				if !got.Entries[i].Marker && got.Entries[i].Ref != before.Entries[i].Ref {
					t.Errorf("entry %d: %q, was %q", i, got.Entries[i].Ref, before.Entries[i].Ref)
				}
			}
		})
	}
}

func TestChannels_ImportPreviewCountsAndWritesNothing(t *testing.T) {
	e := newEnvWith(t, mock.New())
	bq, before := entryBouquet(t, e, "Streams") // holds Cam, Das Erste, a placeholder and ZDF HD
	file := "#NAME Other\n" +
		"#SERVICE " + entryZDF + "\n#DESCRIPTION ZDF HD\n" + // already there
		"#SERVICE 1:0:19:2EE3:441:1:C00000:0:0:0:\n#DESCRIPTION RTL Television\n" + // new, known to the box
		"#SERVICE 1:0:19:FFFF:FFFF:FFFF:C00000:0:0:0:\n#DESCRIPTION Nowhere\n" + // unknown to this box
		"#SERVICE 4097:0:1:0:0:0:0:0:0:0:http%3a//new.example/b:Brand\n#DESCRIPTION Brand\n" +
		"#SERVICE 4097:0:1:0:0:0:0:0:0:0:http%3a//new.example/b:Brand again\n#DESCRIPTION Brand again\n" + // the file holds it twice
		"#SERVICE 1:7:1:0:0:0:0:0:0:0:FROM BOUQUET \"userbouquet.x.tv\" ORDER BY bouquet\n"
	a, _ := e.importPlan(t, "bouquet="+urlq(bq), file, 200)
	c := a.Counts
	if c.Total != 6 || c.New != 2 || c.Already != 1 || c.Unknown != 1 || c.Twice != 1 || c.Invalid != 1 || c.Streams != 1 {
		t.Fatalf("counts: %+v", c)
	}
	reasons := map[string]string{}
	for _, s := range a.Skipped {
		reasons[s.Name] = s.Reason
	}
	if reasons["Nowhere"] != "unknown" || reasons["Brand again"] != "duplicate" {
		t.Errorf("skipped: %+v", a.Skipped)
	}
	if after := e.entries(t, bq); names(after) != names(before) {
		t.Fatalf("a preview writes nothing: %q, was %q", names(after), names(before))
	}
	backups := e.backupCount(t)
	e.applyPlan2(t, a.Plan.ID, 200)
	if n := e.backupCount(t) - backups; n != 1 {
		t.Errorf("one plan, one backup; got %d", n)
	}
	after := e.entries(t, bq)
	if got, want := names(after), names(before)+"|RTL Television|Brand"; got != want {
		t.Fatalf("after: %q, want %q", got, want)
	}
	// Doing the same again adds nothing.
	_, b := e.importPlan(t, "bouquet="+urlq(bq), file, http.StatusConflict)
	if !strings.Contains(string(b), "channels_import_empty") {
		t.Errorf("the second time: %s", b)
	}
}

func TestChannels_ImportFailureRestoresTheBackup(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	bq, before := entryBouquet(t, e, "Streams")
	a, _ := e.importPlan(t, "bouquet="+urlq(bq), "#EXTM3U\n#EXTINF:-1,One\nhttp://one.example/a\n#EXTINF:-1,Two\nhttp://two.example/b\n", 200)
	m.FailEditor = "addservicetobouquet"
	b := e.applyPlan2(t, a.Plan.ID, http.StatusConflict)
	if !strings.Contains(string(b), "channels_restored") || m.Restores != 1 {
		t.Fatalf("expected a restore: %s (restores %d)", b, m.Restores)
	}
	if after := e.entries(t, bq); names(after) != names(before) {
		t.Fatalf("restored: %q, was %q", names(after), names(before))
	}
}

func TestChannels_ImportM3UGroupsBecomeHeadingsAndLoginPlaceholdersAreCounted(t *testing.T) {
	e := newEnvWith(t, mock.New())
	file := "#EXTM3U\n" +
		"#EXTINF:-1 group-title=\"News\",Alpha\nhttp://USER:PASS@tv.example/a\n" +
		"#EXTINF:-1 group-title=\"News\",Beta\nhttp://tv.example/b\n" +
		"#EXTINF:-1 group-title=\"Kids\",Gamma\nhttp://tv.example/c\n"
	a, _ := e.importPlan(t, "newName=Net&kind=tv&headings=1", file, 200)
	if a.Counts.Headings != 2 || a.Counts.New != 3 || a.Counts.Masked != 1 {
		t.Fatalf("counts: %+v", a.Counts)
	}
	e.applyPlan2(t, a.Plan.ID, 200)
	var list struct {
		Bouquets []struct{ Ref, Name string } `json:"bouquets"`
	}
	e.json(t, "GET", "/api/v1/channels/bouquets", "", nil, 200, &list)
	for _, b := range list.Bouquets {
		if b.Name == "Net (TV)" {
			if got := names(e.entries(t, b.Ref)); got != "News|Alpha|Beta|Kids|Gamma" {
				t.Fatalf("entries: %q", got)
			}
			return
		}
	}
	t.Fatal("the new bouquet is missing")
}

func TestChannels_ImportCSVWithAnAddress(t *testing.T) {
	e := newEnvWith(t, mock.New())
	a, _ := e.importPlan(t, "newName=Table&kind=tv", "name;address;type\nPlain;http://a.example/x;1\nDefault;http://b.example/y;\n", 200)
	e.applyPlan2(t, a.Plan.ID, 200)
	var list struct {
		Bouquets []struct{ Ref, Name string } `json:"bouquets"`
	}
	e.json(t, "GET", "/api/v1/channels/bouquets", "", nil, 200, &list)
	for _, b := range list.Bouquets {
		if b.Name == "Table (TV)" {
			got := e.entries(t, b.Ref).Entries
			if len(got) != 2 || !strings.HasPrefix(got[0].Ref, "1:0:1:") || !strings.HasPrefix(got[1].Ref, "4097:") {
				t.Fatalf("entries: %+v", got)
			}
			return
		}
	}
	t.Fatal("the new bouquet is missing")
}

func TestChannels_ImportRefusals(t *testing.T) {
	e := newEnvWith(t, mock.New())
	bq, _ := entryBouquet(t, e, "Streams")
	m3u := "#EXTM3U\n#EXTINF:-1,One\nhttp://one.example/a\n"
	for _, c := range []struct{ query, file, code string }{
		{"newName=X&kind=tv", "this is not a list", "channels_import_format"},
		{"", m3u, "validation_failed"},                                           // no target
		{"bouquet=" + urlq(bq) + "&newName=X&kind=tv", m3u, "validation_failed"}, // two targets
		{"newName=X", m3u, "validation_failed"},                                  // no kind
		{"bouquet=nope", m3u, "validation_failed"},
		{"newName=Streams&kind=tv", m3u, "iptv_bouquet_exists"},
		{"newName=X&kind=tv&format=csv", m3u, "channels_import_format"},
	} {
		resp, b := e.do(t, "POST", importPath+c.query, c.file, nil)
		if resp.StatusCode < 400 || !strings.Contains(string(b), c.code) {
			t.Errorf("%q: %d %s (want %s)", c.query, resp.StatusCode, b, c.code)
		}
	}
}

// --- tidy up ------------------------------------------------------------------

func TestChannels_TidyFindsDuplicates(t *testing.T) {
	e := newEnvWith(t, mock.New())
	ref := e.createBouquet(t, "Dups")
	d := `{"ref":` + jsonStr(ref) + `,"kind":"tv","entries":[
		{"ref":` + jsonStr(streamNews) + `,"name":"Das Erste"},
		{"ref":` + jsonStr(`1:0:1:0:0:0:0:0:0:0:http%3a//news.example/live.m3u8`) + `,"name":"News mirror"},
		{"ref":` + jsonStr(`4097:0:1:0:0:0:0:0:0:0:http%3a//other.example/a`) + `,"name":"Beta"},
		{"ref":` + jsonStr(`4097:0:1:0:0:0:0:0:0:0:http%3a//other.example/b`) + `,"name":"Beta HD"},
		{"ref":` + jsonStr(entryZDF) + `,"name":"ZDF HD"}]}`
	e.planAndApply(t, "/api/v1/channels/bouquet/plan", d, 200)
	var got struct {
		Groups []struct {
			Reason  string
			Bouquet string
			Entries []struct {
				Name     string
				Position int
				Keep     bool
				Host     string
			}
		}
		Scanned int
	}
	e.json(t, "POST", "/api/v1/channels/tidy/duplicates", `{"bouquets":[`+jsonStr(ref)+`]}`, nil, 200, &got)
	if got.Scanned != 1 || len(got.Groups) != 2 {
		t.Fatalf("groups: %+v", got)
	}
	if g := got.Groups[0]; g.Reason != "address" || len(g.Entries) != 2 || !g.Entries[0].Keep || g.Entries[1].Keep || g.Entries[0].Host != "news.example" {
		t.Errorf("address group: %+v", g)
	}
	if g := got.Groups[1]; g.Reason != "name" || g.Entries[0].Name != "Beta" || g.Entries[1].Position != 4 {
		t.Errorf("name group: %+v", g)
	}
	// Every bouquet when none is named; the box's own bouquets have none.
	var all struct{ Scanned int }
	e.json(t, "POST", "/api/v1/channels/tidy/duplicates", `{"bouquets":[]}`, nil, 200, &all)
	if all.Scanned < 3 {
		t.Errorf("scanned %d", all.Scanned)
	}
}



// A bouquet can hold one channel twice (the box allows it); tidying keeps the first.
func TestChannels_TidyRemovesTheSecondOfTheSameChannel(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	bq := e.createBouquet(t, "Twice")
	for i, ref := range []string{entryZDF, erste, entryZDF} {
		if err := m.AddToBouquet(context.Background(), bq, ref, "", []string{"ZDF HD", "Das Erste", "ZDF HD"}[i]); err != nil {
			t.Fatal(err)
		}
	}
	var got struct {
		Groups []struct {
			Reason  string
			Entries []struct {
				Position int
				Keep     bool
			}
		}
	}
	e.json(t, "POST", "/api/v1/channels/tidy/duplicates", `{"bouquets":[`+jsonStr(bq)+`]}`, nil, 200, &got)
	if len(got.Groups) != 1 || got.Groups[0].Reason != "reference" || len(got.Groups[0].Entries) != 2 || got.Groups[0].Entries[1].Position != 3 {
		t.Fatalf("groups: %+v", got)
	}
	before := e.entries(t, bq)
	draft := `{"ref":` + jsonStr(bq) + `,"kind":"tv","entries":[` +
		`{"ref":` + jsonStr(before.Entries[0].Ref) + `,"name":` + jsonStr(before.Entries[0].Name) + `},` +
		`{"ref":` + jsonStr(before.Entries[1].Ref) + `,"name":` + jsonStr(before.Entries[1].Name) + `}]}`
	e.planAndApply(t, "/api/v1/channels/bouquet/plan", draft, 200)
	after := e.entries(t, bq)
	if len(after.Entries) != 2 || after.Entries[0].Ref != before.Entries[0].Ref || after.Entries[1].Ref != before.Entries[1].Ref {
		t.Fatalf("after: %+v, was %+v", after, before)
	}
}
