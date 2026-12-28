package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// R5: pictures that reach the TV. The TV shows the set Gemini's gpsettings
// names and finds a picture by the first ten fields of the reference.

// tvSet makes a picon set and the gpsettings that names it, for the next env.
func tvSet(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	set := filepath.Join(dir, "pool", "tvset")
	if err := os.MkdirAll(set, 0o755); err != nil {
		t.Fatal(err)
	}
	gp := filepath.Join(dir, "gpsettings")
	os.WriteFile(gp, []byte("config.x.y=1\nconfig.gwidgets.picon_channel="+set+"/\nconfig.z=2\n"), 0o644)
	oldGP, oldDirs, oldStd := testGPSettings, testPiconDirs, testStandardPicons
	testGPSettings, testPiconDirs, testStandardPicons = gp, []string{filepath.Join(dir, "pool")}, []string{filepath.Join(dir, "none")}
	t.Cleanup(func() { testGPSettings, testPiconDirs, testStandardPicons = oldGP, oldDirs, oldStd })
	return set
}

type activeResp struct {
	Set     *struct{ Name, Path, Source string } `json:"set"`
	Local   bool                                  `json:"local"`
	Applied int                                   `json:"applied"`
	Missing int                                   `json:"missing"`
}

func (e *env) active(t *testing.T) activeResp {
	t.Helper()
	var a activeResp
	e.json(t, "GET", "/api/v1/channels/logo/active", "", nil, 200, &a)
	return a
}

func (e *env) upload(t *testing.T, ref string) map[string]any {
	t.Helper()
	resp, b := e.doRaw(t, "POST", "/api/v1/channels/logo/upload?ref="+url.QueryEscape(ref), testPNG(t), "image/png")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upload: %d %s", resp.StatusCode, b)
	}
	var out map[string]any
	json.Unmarshal(b, &out)
	return out
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	_, b := newEnv(t).logoGET(t, "/api/v1/channels/logo/preview?path=countries%2Fgermany%2Frtl-de.png")
	if !bytes.HasPrefix(b, []byte("\x89PNG")) {
		t.Skip("no test picture")
	}
	return b
}

func TestChannelLogos_TheActiveSetIsTheOneGeminiNames(t *testing.T) {
	set := tvSet(t)
	e := newEnv(t)
	a := e.active(t)
	if a.Set == nil || a.Set.Path != set || a.Set.Source != "gemini" || a.Set.Name != "tvset" || !a.Local {
		t.Fatalf("active: %+v", a)
	}
}

func TestChannelLogos_NoGeminiFallsBackToAStandardFolderThenNothing(t *testing.T) {
	std := t.TempDir()
	os.WriteFile(filepath.Join(std, "x.png"), []byte("\x89PNG"), 0o644)
	oldGP, oldStd := testGPSettings, testStandardPicons
	testGPSettings, testStandardPicons = "/nonexistent/gp", []string{"/nonexistent/a", std}
	t.Cleanup(func() { testGPSettings, testStandardPicons = oldGP, oldStd })
	if a := newEnv(t).active(t); a.Set == nil || a.Set.Path != std || a.Set.Source != "standard" {
		t.Fatalf("standard: %+v", a)
	}
	testStandardPicons = []string{"/nonexistent/a"}
	if a := newEnv(t).active(t); a.Set != nil || a.Local {
		t.Fatalf("none: %+v", a)
	}
}

func TestChannelLogos_APictureIsWrittenIntoTheSetAndTheOriginalComesBack(t *testing.T) {
	set := tvSet(t)
	file := filepath.Join(set, "1_0_19_2EE3_441_1_C00000_0_0_0.png")
	orig := []byte("\x89PNG original")
	os.WriteFile(file, orig, 0o644)
	e := newEnv(t)
	out := e.upload(t, logoRef)
	if out["applied"] != "written" || out["set"] != "tvset" || out["identity"] != "tuner" {
		t.Fatalf("answer: %v", out)
	}
	got, _ := os.ReadFile(file)
	if bytes.Equal(got, orig) || !bytes.HasPrefix(got, []byte("\x89PNG")) {
		t.Fatal("the picture was not written into the set")
	}
	if kept, _ := os.ReadFile(file + ".dhorig"); !bytes.Equal(kept, orig) {
		t.Fatal("the original was not kept next to it")
	}
	// A second pick does not lose the original.
	e.upload(t, logoRef)
	if kept, _ := os.ReadFile(file + ".dhorig"); !bytes.Equal(kept, orig) {
		t.Fatal("the second pick overwrote the original")
	}
	if a := e.active(t); a.Applied != 1 || a.Missing != 0 {
		t.Fatalf("active: %+v", a)
	}

	// The set loses the file: a quiet count, and "apply again" fills it.
	os.Remove(file)
	if a := e.active(t); a.Missing != 1 {
		t.Fatalf("missing: %+v", a)
	}
	var re struct{ Written int }
	e.json(t, "POST", "/api/v1/channels/logo/reapply", "", nil, 200, &re)
	if _, err := os.Stat(file); err != nil || re.Written != 1 {
		t.Fatalf("reapply: %v %+v", err, re)
	}
	if a := e.active(t); a.Missing != 0 {
		t.Fatalf("after reapply: %+v", a)
	}

	// Back to automatic: the original returns.
	if resp, _ := e.do(t, "DELETE", "/api/v1/channels/logo?ref="+url.QueryEscape(logoRef), "", nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("reset: %d", resp.StatusCode)
	}
	if got, _ := os.ReadFile(file); !bytes.Equal(got, orig) {
		t.Fatal("the original did not come back")
	}
	if _, err := os.Stat(file + ".dhorig"); err == nil {
		t.Fatal("the kept copy should be gone")
	}
}

func TestChannelLogos_AFileThatWasNotThereIsRemovedAgain(t *testing.T) {
	set := tvSet(t)
	e := newEnv(t)
	e.upload(t, logoRef)
	file := filepath.Join(set, "1_0_19_2EE3_441_1_C00000_0_0_0.png")
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("not written: %v", err)
	}
	e.do(t, "DELETE", "/api/v1/channels/logo?ref="+url.QueryEscape(logoRef), "", nil)
	if _, err := os.Stat(file); err == nil {
		t.Fatal("the file DreamHub made should be gone")
	}
}

func TestChannelLogos_FileNameFollowsTheTVsResolver(t *testing.T) {
	set := tvSet(t)
	e := newEnv(t)
	// A DVB-T channel: the namespace is EEEE0000 whatever its low half says; the flags field is 0.
	e.upload(t, "1:20:1:3E9:1F4:1:EEEE0A1B:0:0:0:")
	if _, err := os.Stat(filepath.Join(set, "1_0_1_3E9_1F4_1_EEEE0000_0_0_0.png")); err != nil {
		t.Fatalf("DVB-T name: %v", err)
	}
}

func TestChannelLogos_WithoutASetThePictureStaysDreamHubs(t *testing.T) {
	e := newEnv(t)
	out := e.upload(t, logoRef)
	if out["applied"] != "remote" {
		t.Fatalf("answer: %v", out)
	}
	if resp, _ := e.logoGET(t, "/api/v1/channels/picon?ref="+url.QueryEscape(logoRef)+"&name=x"); resp.StatusCode != http.StatusOK {
		t.Fatal("DreamHub should still show its own copy")
	}
}

func TestChannelLogos_ASharedIdentityIsNotWrittenAndAnOwnOneIs(t *testing.T) {
	set := tvSet(t)
	e := newEnvWith(t, mock.New())
	bq, before := entryBouquet(t, e, "Streams")
	news := before.Entries[1] // 4097:0:1:0:0:0:0:0:0:0 — the same ten fields as every Vavoo entry
	if out := e.upload(t, news.Ref); out["applied"] != "shared" || out["identity"] != "shared" {
		t.Fatalf("shared: %v", out)
	}
	if files, _ := filepath.Glob(filepath.Join(set, "*.png")); len(files) != 0 {
		t.Fatalf("nothing may be written for a shared identity: %v", files)
	}

	// Giving it an identity of its own is a plan with a backup; the picture follows it.
	backups := e.backupCount(t)
	body := entryBody(bq, news.Ref, `"own":true`)
	_, raw := e.do(t, "POST", "/api/v1/channels/entries/plan", body, nil)
	if !strings.Contains(string(raw), "channel.entry.identity") || strings.Contains(string(raw), "news.example") {
		t.Fatalf("preview: %s", raw)
	}
	e.planAndApply(t, "/api/v1/channels/entries/plan", body, 200)
	if e.backupCount(t)-backups != 1 {
		t.Fatal("one plan, one backup")
	}
	got := e.entries(t, bq).Entries
	if len(got) != len(before.Entries) || got[0].Ref != before.Entries[0].Ref {
		t.Fatalf("the others must stay: %+v", got)
	}
	parts := strings.SplitN(got[1].Ref, ":", 12)
	if len(parts) < 12 || parts[0] != "4097" || parts[1] != "0" || parts[2] != "1" || parts[6] != "D1AB0000" || parts[3] == "0" || parts[10] != "http%3a//news.example/live.m3u8" {
		t.Fatalf("own identity: %q", got[1].Ref)
	}
	files, _ := filepath.Glob(filepath.Join(set, "*.png"))
	want := "1_0_1_" + parts[3] + "_" + parts[4] + "_" + parts[5] + "_D1AB0000_0_0_0.png"
	if len(files) != 1 || filepath.Base(files[0]) != want {
		t.Fatalf("the picture should be in the set as %s: %v", want, files)
	}
	// It has one now: asking again changes nothing, and a later change of the address keeps it.
	if resp, b := e.do(t, "POST", "/api/v1/channels/entries/plan", entryBody(bq, got[1].Ref, `"own":true`), nil); resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "channels_entry_unchanged") && !strings.Contains(string(b), "channels_unchanged") {
		t.Fatalf("again: %d %s", resp.StatusCode, b)
	}
	e.planAndApply(t, "/api/v1/channels/entries/plan", entryBody(bq, got[1].Ref, `"url":"http://other.example/x.m3u8"`), 200)
	if after := e.entries(t, bq).Entries[1].Ref; strings.SplitN(after, ":", 11)[6] != "D1AB0000" || strings.SplitN(after, ":", 11)[3] != parts[3] {
		t.Fatalf("a new address must keep the identity: %q", after)
	}
}

func TestChannelLogos_ATwinsIdentityGivesItsPicture(t *testing.T) {
	tvSet(t)
	e := newEnvWith(t, mock.New())
	bq, before := entryBouquet(t, e, "Streams")
	// Make an entry carry a channel of the box's identity (guide: Das Erste).
	e.planAndApply(t, "/api/v1/channels/entries/plan", entryBody(bq, before.Entries[1].Ref, `"guide":`+jsonStr(erste)), 200)
	twin := e.entries(t, bq).Entries[1]
	if out := e.upload(t, twin.Ref); out["applied"] != "twin" || out["identity"] != "twin" {
		t.Fatalf("twin: %v", out)
	}
	resp, b := e.do(t, "POST", "/api/v1/channels/entries/plan", entryBody(bq, twin.Ref, `"own":true`), nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "channels_entry_twin") {
		t.Fatalf("own for a twin: %d %s", resp.StatusCode, b)
	}
}

func TestChannelLogos_TheIdentityOfTwoEntriesDiffers(t *testing.T) {
	e := newEnvWith(t, mock.New())
	bq, before := entryBouquet(t, e, "Streams")
	body := `{"edits":[{"bouquet":` + jsonStr(bq) + `,"ref":` + jsonStr(before.Entries[0].Ref) + `,"own":true},{"bouquet":` + jsonStr(bq) + `,"ref":` + jsonStr(before.Entries[1].Ref) + `,"own":true}]}`
	e.planAndApply(t, "/api/v1/channels/entries/plan", body, 200)
	got := e.entries(t, bq).Entries
	a, b := strings.SplitN(got[0].Ref, ":", 8), strings.SplitN(got[1].Ref, ":", 8)
	if a[3]+a[4] == b[3]+b[4] {
		t.Fatalf("two entries share an identity: %q %q", got[0].Ref, got[1].Ref)
	}
}
