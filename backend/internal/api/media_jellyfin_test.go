package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// J6: the Jellyfin / Emby preset writes the id tag in the form of the
// connected server, and the plan can end by asking that server to scan.
func TestMedia_BatchRenameJellyfin(t *testing.T) {
	for _, d := range jfDialects {
		t.Run(d.name, func(t *testing.T) {
			box := mock.New()
			put := func(base, title, desc string) string {
				box.FS.Put(mock.Root+base+".ts", "recording")
				box.FS.Put(mock.Root+base+".ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\n"+title+"\n"+desc+"\n1696532400\n")
				return "/" + mock.Root + base + ".ts"
			}
			ep := put("20231005 2015 - RTL - Bones", "Bones", "S03E07 - Der Mann im Keller")
			film := put("20231020 2015 - ARD - Unbekannter Film", "Unbekannter Film", "")
			e := d.envWith(t, box)
			sep := "-"
			if d.name == "emby" {
				sep = "="
			}

			// The preset is offered by the scheme editor, with the tag in the
			// server's form in the examples (Jellyfin's before one is set up).
			var preview struct {
				Presets []struct {
					ID           string `json:"id"`
					FolderMovie  string `json:"folderMovie"`
					FolderSeries string `json:"folderEpisode"`
				} `json:"presets"`
				Examples []struct{ Folder string } `json:"examples"`
			}
			scheme := `{"movie":"{title}","episode":"{title} S{season:02}E{episode:02}","folderMovie":"{title}[ ({year})][ {tmdbTag}]","folderEpisode":"{title}[ {tmdbTag}]/Season {season:02}"}`
			e.json(t, "POST", "/api/v1/media/naming/preview", scheme, nil, 200, &preview)
			found := false
			for _, p := range preview.Presets {
				if p.ID == "jellyfin" {
					found = p.FolderMovie == "{title}[ ({year})][ {tmdbTag}]"
				}
			}
			if !found {
				t.Errorf("the jellyfin preset: %+v", preview.Presets)
			}
			if got := preview.Examples[1].Folder; got != "Heat (1995) [tmdbid-949]" {
				t.Errorf("before a server is set up the tag is Jellyfin's: %q", got)
			}

			d.connect(t, e)
			e.json(t, "PATCH", "/api/v1/settings", `{"values":{"tmdb.apiKey":"k-1234567890",
				"media.naming.movie":"{title}[ ({year})]",
				"media.naming.episode":"{title} - S{season:02}E{episode:02}[ - {episodeTitle}]",
				"media.naming.folderMovie":"{title}[ ({year})][ {tmdbTag}]",
				"media.naming.folderEpisode":"{title}[ ({year})][ {tmdbTag}]/Season {season:02}"}}`, nil, 200, nil)
			e.json(t, "POST", "/api/v1/media/naming/preview", scheme, nil, 200, &preview)
			if got, want := preview.Examples[1].Folder, "Heat (1995) [tmdbid"+sep+"949]"; got != want {
				t.Errorf("the example follows the server's dialect: %q, want %q", got, want)
			}

			type result struct {
				Plan *struct {
					ID      string `json:"id"`
					Changes []struct {
						Type  string `json:"type"`
						After string `json:"after"`
					} `json:"changes"`
				} `json:"plan"`
				Items []struct {
					After  string `json:"after"`
					Folder string `json:"folder"`
				} `json:"items"`
				JellyfinScan *struct {
					Server string `json:"server"`
					Error  string `json:"error"`
				} `json:"jellyfinScan"`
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

			out := plan(fmt.Sprintf(`{"paths":[%q,%q],"source":"tmdb","folders":true}`, ep, film))
			if out.JellyfinScan != nil {
				t.Errorf("no scan step unless asked for: %+v", out.JellyfinScan)
			}
			if f := out.Items[0].Folder; !strings.HasPrefix(f, "Bones (2005) [tmdbid"+sep) || !strings.HasSuffix(f, "]/Season 03") {
				t.Errorf("episode folder with the show's TMDB tag: %q", f)
			}
			if f := out.Items[1].Folder; !strings.HasPrefix(f, "Unbekannter Film (2020) [tmdbid"+sep) || !strings.HasSuffix(f, "]") {
				t.Errorf("film folder with its TMDB tag: %q", f)
			}
			// Without TMDB nothing is guessed.
			out = plan(fmt.Sprintf(`{"paths":[%q],"source":"metadata","folders":true}`, ep))
			if out.Items[0].Folder != "Bones/Season 03" {
				t.Errorf("no database, no tag: %q", out.Items[0].Folder)
			}

			// The scan step: listed in the plan, nothing asked for before apply.
			out = plan(fmt.Sprintf(`{"paths":[%q,%q],"source":"tmdb","folders":true,"jellyfinScan":true}`, ep, film))
			if out.JellyfinScan == nil || out.JellyfinScan.Server != d.kind || out.Plan == nil {
				t.Fatalf("scan step: %+v", out.JellyfinScan)
			}
			listed := 0
			for _, c := range out.Plan.Changes {
				if c.Type == "jellyfin.scan" {
					listed++
				}
			}
			if listed != 1 {
				t.Errorf("the plan lists the scan once: %+v", out.Plan.Changes)
			}
			if e.jellyfin.Scans != 0 {
				t.Fatalf("a preview scans nothing: %d", e.jellyfin.Scans)
			}
			resp, b := e.apply(t, out.Plan.ID)
			if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), `"jellyfinScan":"done"`) {
				t.Fatalf("apply: %d %s", resp.StatusCode, b)
			}
			if e.jellyfin.Scans != 1 {
				t.Errorf("the server is asked once: %d", e.jellyfin.Scans)
			}
			if strings.Contains(string(b), d.key) {
				t.Errorf("the key never shows: %s", b)
			}
		})
	}
}

func TestMedia_BatchRenameJellyfinScanDegrades(t *testing.T) {
	box := mock.New()
	box.FS.Put(mock.Root+"Bones.ts", "recording")
	box.FS.Put(mock.Root+"Bones.ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\nBones\nS03E07 - Der Mann im Keller\n1696532400\n")
	p := "/" + mock.Root + "Bones.ts"
	d := jfDialects[0]
	e := d.envWith(t, box)

	type result struct {
		Plan *struct {
			ID string `json:"id"`
		} `json:"plan"`
		JellyfinScan *struct {
			Error string `json:"error"`
		} `json:"jellyfinScan"`
	}
	plan := func() result {
		t.Helper()
		_, b := e.do(t, "POST", "/api/v1/media/rename/batch/plan", fmt.Sprintf(`{"paths":[%q],"jellyfinScan":true}`, p), nil)
		var out result
		if json.Unmarshal(b, &out) != nil || out.Plan == nil || out.JellyfinScan == nil {
			t.Fatalf("plan: %s", b)
		}
		return out
	}
	if out := plan(); out.JellyfinScan.Error != "jellyfin_not_configured" {
		t.Errorf("no server set up: %+v", out.JellyfinScan)
	}

	d.connect(t, e)
	e.jellyfin.Offline = true
	out := plan()
	if out.JellyfinScan.Error != "jellyfin_offline" {
		t.Errorf("server switched off: %+v", out.JellyfinScan)
	}
	// The rename itself is not held back by it.
	resp, b := e.apply(t, out.Plan.ID)
	if resp.StatusCode != http.StatusOK || strings.Contains(string(b), "jellyfinScan") {
		t.Fatalf("apply without the scan: %d %s", resp.StatusCode, b)
	}
	if _, err := box.FS.ReadFile(mock.Root + "Bones - S03E07 - Der Mann im Keller.ts"); err != nil {
		t.Errorf("renamed: %v", err)
	}
}

// Names with brackets and an equals sign (a film's own title, and the tag the
// preset adds) go through a rename, a folder move and its undo unchanged.
func TestMedia_BatchRenameJellyfinOddNamesAndUndo(t *testing.T) {
	for _, d := range jfDialects {
		t.Run(d.name, func(t *testing.T) {
			box := mock.New()
			base := "20231020 2015 - ARD - Raw"
			box.FS.Put(mock.Root+base+".ts", "recording")
			box.FS.Put(mock.Root+base+".ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\nFilm [Cut] a=b (2020)\n\n1696532400\n")
			p := "/" + mock.Root + base + ".ts"
			e := d.envWith(t, box)
			d.connect(t, e)
			e.json(t, "PATCH", "/api/v1/settings", `{"values":{
				"media.naming.movie":"{title}[ ({year})]",
				"media.naming.episode":"{title} - S{season:02}E{episode:02}[ - {episodeTitle}]",
				"media.naming.folderMovie":"{title}[ ({year})][ {tmdbTag}]",
				"media.naming.folderEpisode":"{title}[ ({year})][ {tmdbTag}]/Season {season:02}"}}`, nil, 200, nil)

			var out struct {
				Plan *struct {
					ID string `json:"id"`
				} `json:"plan"`
			}
			resp, b := e.do(t, "POST", "/api/v1/media/rename/batch/plan", fmt.Sprintf(`{"paths":[%q],"source":"metadata","folders":true}`, p), nil)
			if json.Unmarshal(b, &out) != nil || resp.StatusCode != 200 || out.Plan == nil {
				t.Fatalf("plan: %d %s", resp.StatusCode, b)
			}
			if resp, b = e.apply(t, out.Plan.ID); resp.StatusCode != http.StatusOK {
				t.Fatalf("apply: %d %s", resp.StatusCode, b)
			}
			var moved string
			for _, f := range box.FS.Paths() {
				if strings.HasSuffix(f, ".ts") && strings.Contains(f, "Film [Cut]") {
					moved = f
				}
			}
			if !strings.Contains(moved, "Film [Cut] a=b (2020)/Film [Cut] a=b (2020).ts") {
				t.Fatalf("brackets and = survive the rename: %q in %v", moved, box.FS.Paths())
			}

			var latest struct {
				Batch *struct {
					ID int64 `json:"id"`
				} `json:"batch"`
			}
			_, b = e.do(t, "GET", "/api/v1/media/rename/undo", "", nil)
			json.Unmarshal(b, &latest)
			if latest.Batch == nil {
				t.Fatalf("no batch to undo: %s", b)
			}
			resp, b = e.do(t, "POST", "/api/v1/media/rename/undo/plan", fmt.Sprintf(`{"id":%d}`, latest.Batch.ID), nil)
			out.Plan = nil
			if json.Unmarshal(b, &out) != nil || resp.StatusCode != 200 || out.Plan == nil {
				t.Fatalf("undo plan: %d %s", resp.StatusCode, b)
			}
			if resp, b = e.apply(t, out.Plan.ID); resp.StatusCode != http.StatusOK {
				t.Fatalf("undo apply: %d %s", resp.StatusCode, b)
			}
			if _, err := box.FS.ReadFile(mock.Root + base + ".ts"); err != nil {
				t.Errorf("the original name is back: %v (%v)", err, box.FS.Paths())
			}
		})
	}
}
