package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// R5: the Plex preset names a series and a film the way Plex wants them —
// the id tags and the year in the folder, Season 00 for a special — and the
// plan can end by asking the connected Plex to scan.
func TestMedia_BatchRenamePlex(t *testing.T) {
	box := mock.New()
	put := func(base, title, desc string) string {
		box.FS.Put(mock.Root+base+".ts", "recording")
		box.FS.Put(mock.Root+base+".ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\n"+title+"\n"+desc+"\n1696532400\n")
		return "/" + mock.Root + base + ".ts"
	}
	ep := put("20231005 2015 - RTL - Bones", "Bones", "S03E07 - Der Mann im Keller")
	special := put("20231006 2015 - RTL - Bones Special", "Bones", "S00E02 - Making of")
	film := put("20231020 2015 - ARD - Unbekannter Film", "Unbekannter Film", "")
	e := newEnvWith(t, box)
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"tmdb.apiKey":"k-1234567890",
		"media.naming.movie":"{title}[ ({year})]",
		"media.naming.episode":"{title} - s{season:02}e{episode:02}[ - {episodeTitle}]",
		"media.naming.folderMovie":"{title}[ ({year})][ {tmdbId}]",
		"media.naming.folderEpisode":"{title}[ ({year})][ {tvdbId}]/Season {season:02}"}}`, nil)
	connectPlex(t, e)

	type item struct {
		Before string `json:"before"`
		After  string `json:"after"`
		Folder string `json:"folder"`
		Status string `json:"status"`
	}
	type result struct {
		Plan *struct {
			ID      string `json:"id"`
			Changes []struct {
				Type  string `json:"type"`
				After string `json:"after"`
			} `json:"changes"`
		} `json:"plan"`
		Items    []item `json:"items"`
		PlexScan *struct {
			Libraries []struct{ ID, Title string } `json:"libraries"`
			Error     string                       `json:"error"`
		} `json:"plexScan"`
	}
	plan := func(body string) result {
		t.Helper()
		resp, b := e.do(t, "POST", "/api/v1/media/rename/batch/plan", body, nil)
		var out result
		if resp.StatusCode != http.StatusOK || json.Unmarshal(b, &out) != nil {
			t.Fatalf("plan: %d %s", resp.StatusCode, b)
		}
		return out
	}

	out := plan(fmt.Sprintf(`{"paths":[%q,%q,%q],"source":"tmdb","folders":true}`, ep, special, film))
	if out.PlexScan != nil {
		t.Errorf("no scan step unless asked for: %+v", out.PlexScan)
	}
	got := out.Items
	if got[0].After != "Bones - s03e07 - Der Mann im Keller" || got[0].Folder != "Bones (2005) {tvdb-71004}/Season 03" {
		t.Errorf("episode: %+v", got[0])
	}
	if got[1].After != "Bones - s00e02 - Making of" || got[1].Folder != "Bones (2005) {tvdb-71004}/Season 00" {
		t.Errorf("a special is Season 00: %+v", got[1])
	}
	if !strings.HasPrefix(got[2].Folder, "Unbekannter Film (2020) {tmdb-") || !strings.HasSuffix(got[2].Folder, "}") {
		t.Errorf("film folder with its TMDB tag: %+v", got[2])
	}

	// Without TMDB nothing is guessed: the tags and the year are left out.
	out = plan(fmt.Sprintf(`{"paths":[%q],"source":"metadata","folders":true}`, ep))
	if out.Items[0].Folder != "Bones/Season 03" {
		t.Errorf("no database, no tag: %+v", out.Items[0])
	}

	// With the scan step: the libraries are listed in the plan, and Plex is
	// asked once the files have moved.
	out = plan(fmt.Sprintf(`{"paths":[%q,%q],"source":"tmdb","folders":true,"plexScan":true}`, ep, film))
	if out.PlexScan == nil || len(out.PlexScan.Libraries) != 2 || out.Plan == nil {
		t.Fatalf("scan step: %+v", out.PlexScan)
	}
	listed := 0
	for _, c := range out.Plan.Changes {
		if c.Type == "plex.scan" {
			listed++
		}
	}
	if listed != 2 {
		t.Errorf("the plan lists each library it will scan: %+v", out.Plan.Changes)
	}
	if len(e.plex.Scanned) != 0 {
		t.Fatalf("a preview scans nothing: %v", e.plex.Scanned)
	}
	resp, b := e.apply(t, out.Plan.ID)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), `"plexScan":"done"`) {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	if strings.Join(e.plex.Scanned, ",") != "1,2" && strings.Join(e.plex.Scanned, ",") != "2,1" {
		t.Errorf("both libraries are scanned: %v", e.plex.Scanned)
	}
}

func TestMedia_BatchRenamePlexScanDegrades(t *testing.T) {
	box := mock.New()
	box.FS.Put(mock.Root+"Bones.ts", "recording")
	box.FS.Put(mock.Root+"Bones.ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\nBones\nS03E07 - Der Mann im Keller\n1696532400\n")
	p := "/" + mock.Root + "Bones.ts"
	e := newEnvWith(t, box)

	type result struct {
		Plan *struct {
			ID string `json:"id"`
		} `json:"plan"`
		PlexScan *struct {
			Error string `json:"error"`
		} `json:"plexScan"`
	}
	plan := func() result {
		t.Helper()
		_, b := e.do(t, "POST", "/api/v1/media/rename/batch/plan", fmt.Sprintf(`{"paths":[%q],"plexScan":true}`, p), nil)
		var out result
		if json.Unmarshal(b, &out) != nil || out.Plan == nil || out.PlexScan == nil {
			t.Fatalf("plan: %s", b)
		}
		return out
	}
	if out := plan(); out.PlexScan.Error != "plex_not_configured" {
		t.Errorf("no Plex set up: %+v", out.PlexScan)
	}

	connectPlex(t, e)
	e.plex.Offline = true
	out := plan()
	if out.PlexScan.Error != "plex_offline" {
		t.Errorf("Plex switched off: %+v", out.PlexScan)
	}
	// The rename itself is not held back by it.
	resp, b := e.apply(t, out.Plan.ID)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(b), "plexScan") {
		t.Fatalf("apply without the scan: %d %s", resp.StatusCode, b)
	}
	if _, err := box.FS.ReadFile(mock.Root + "Bones - S03E07 - Der Mann im Keller.ts"); err != nil {
		t.Errorf("renamed: %v", err)
	}
}
