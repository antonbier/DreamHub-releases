package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

// R6: "Write Kodi files" puts tvshow.nfo and the show's artwork into the
// series folder, an episodedetails .nfo next to each episode and a movie .nfo
// with poster and logo next to a film — never over a file that is there.
func TestMedia_KodiFiles(t *testing.T) {
	box := mock.New()
	put := func(rel, title, desc string) string {
		box.FS.Put(mock.Root+rel+".ts", "recording")
		box.FS.Put(mock.Root+rel+".ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\n"+title+"\n"+desc+"\n1696532400\n")
		return mock.Root + rel + ".ts"
	}
	show := "Bones (2005) {tvdb-71004}"
	ep := put(show+"/Season 03/Bones - s03e07 - Der Mann im Keller", "Bones", "Ein Fall im Keller.")
	ep2 := put(show+"/Season 03/Bones - s03e08 - Das Mädchen im Brunnen", "Bones", "")
	film := put("Unbekannter Film (2020)", "Unbekannter Film", "")
	loose := put("Bones - s04e07 - Die Knochen der Lüge", "Bones", "")
	box.FS.Put(mock.Root+show+"/poster.png", "own poster")
	box.FS.Put(mock.Root+show+"/Season 03/Bones - s03e08 - Das Mädchen im Brunnen.nfo", "own nfo")
	e := newEnvWith(t, box)
	body := fmt.Sprintf(`{"paths":[%q,%q,%q,%q]}`, ep, ep2, film, loose)

	if resp, b := e.do(t, "POST", "/api/v1/media/kodi/plan", body, nil); resp.StatusCode != http.StatusConflict {
		t.Fatalf("without a TMDB key: %d %s", resp.StatusCode, b)
	}
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"tmdb.apiKey":"k-1234567890","fanart.apiKey":"f-1234567890"}}`, nil)

	type item struct {
		Kind   string   `json:"kind"`
		Status string   `json:"status"`
		Reason string   `json:"reason"`
		Show   string   `json:"show"`
		Files  []string `json:"files"`
		Kept   []string `json:"kept"`
	}
	var out struct {
		Plan *struct {
			ID      string `json:"id"`
			Changes []struct {
				Type, After string
			} `json:"changes"`
		} `json:"plan"`
		Items []item `json:"items"`
		Shows []struct {
			Folder string   `json:"folder"`
			Files  []string `json:"files"`
			Kept   []string `json:"kept"`
		} `json:"shows"`
		Fanart bool `json:"fanart"`
	}
	resp, b := e.do(t, "POST", "/api/v1/media/kodi/plan", body, nil)
	if resp.StatusCode != http.StatusOK || json.Unmarshal(b, &out) != nil || out.Plan == nil || len(out.Items) != 4 {
		t.Fatalf("plan: %d %s", resp.StatusCode, b)
	}
	if !out.Fanart {
		t.Error("the fanart.tv key is set")
	}
	if it := out.Items[0]; it.Kind != "episode" || it.Status != "write" || it.Show != show ||
		strings.Join(it.Files, "|") != "Bones - s03e07 - Der Mann im Keller.nfo" {
		t.Errorf("episode: %+v", it)
	}
	if it := out.Items[1]; it.Status != "has_files" || len(it.Files) != 0 || strings.Join(it.Kept, "|") != "Bones - s03e08 - Das Mädchen im Brunnen.nfo" {
		t.Errorf("an existing .nfo stays: %+v", it)
	}
	// The mock's pictures are PNGs; the film has no backdrop.
	if it := out.Items[2]; it.Kind != "movie" || it.Status != "write" ||
		strings.Join(it.Files, "|") != "Unbekannter Film (2020).nfo|Unbekannter Film (2020)-poster.png|Unbekannter Film (2020)-clearlogo.png" {
		t.Errorf("film: %+v", it)
	}
	if it := out.Items[3]; it.Status != "skipped" || it.Reason != "no_show_folder" {
		t.Errorf("an episode outside a series folder: %+v", it)
	}
	if len(out.Shows) != 1 || out.Shows[0].Folder != show ||
		strings.Join(out.Shows[0].Files, "|") != "tvshow.nfo|clearlogo.png|season03-poster.png" ||
		strings.Join(out.Shows[0].Kept, "|") != "poster.png" {
		t.Errorf("show files: %+v", out.Shows)
	}
	if len(out.Plan.Changes) != 7 {
		t.Errorf("one change per file: %+v", out.Plan.Changes)
	}

	if resp, b := e.apply(t, out.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	read := func(rel string) string {
		t.Helper()
		data, err := box.FS.ReadFile(mock.Root + rel)
		if err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
		return string(data)
	}
	tv := read(show + "/tvshow.nfo")
	for _, want := range []string{"<tvshow>", "<title>Bones - Die Knochenjägerin</title>", "<originaltitle>Bones</originaltitle>",
		"<premiered>2005-09-13</premiered>", "<genre>Krimi</genre>", `<uniqueid type="tmdb" default="true">1004</uniqueid>`,
		`<uniqueid type="tvdb">71004</uniqueid>`, `<uniqueid type="imdb">tt0001004</uniqueid>`} {
		if !strings.Contains(tv, want) {
			t.Errorf("tvshow.nfo lacks %s:\n%s", want, tv)
		}
	}
	epNFO := read(show + "/Season 03/Bones - s03e07 - Der Mann im Keller.nfo")
	for _, want := range []string{"<episodedetails>", "<title>Der Mann im Keller</title>", "<season>3</season>", "<episode>7</episode>",
		"<aired>2007-11-05</aired>", "Skelett", `<uniqueid type="tmdb" default="true">400307</uniqueid>`} {
		if !strings.Contains(epNFO, want) {
			t.Errorf("episode .nfo lacks %s:\n%s", want, epNFO)
		}
	}
	if m := read("Unbekannter Film (2020).nfo"); !strings.Contains(m, "<movie>") || !strings.Contains(m, `<uniqueid type="tmdb" default="true">9999</uniqueid>`) {
		t.Errorf("movie.nfo:\n%s", m)
	}
	if logo := read("Unbekannter Film (2020)-clearlogo.png"); http.DetectContentType([]byte(logo)) != "image/png" {
		t.Error("the logo is a PNG")
	}
	if read(show+"/poster.png") != "own poster" || read(show+"/Season 03/Bones - s03e08 - Das Mädchen im Brunnen.nfo") != "own nfo" {
		t.Error("files that were there must stay untouched")
	}

	// Planned again: everything is there, nothing to do.
	_, b = e.do(t, "POST", "/api/v1/media/kodi/plan", fmt.Sprintf(`{"paths":[%q,%q]}`, ep, film), nil)
	out.Plan = nil
	json.Unmarshal(b, &out)
	if out.Plan != nil || out.Items[0].Status != "has_files" || out.Items[1].Status != "has_files" {
		t.Errorf("nothing left to write: %s", b)
	}
}

// A file that appears after the preview stops the plan; nothing is written.
func TestMedia_KodiFilesStale(t *testing.T) {
	box := mock.New()
	box.FS.Put(mock.Root+"Unbekannter Film (2020).ts", "recording")
	e := newEnvWith(t, box)
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"tmdb.apiKey":"k-1234567890"}}`, nil)
	var out struct {
		Plan *struct {
			ID string `json:"id"`
		} `json:"plan"`
		Items []struct {
			Files []string `json:"files"`
		} `json:"items"`
		Fanart bool `json:"fanart"`
	}
	_, b := e.do(t, "POST", "/api/v1/media/kodi/plan", fmt.Sprintf(`{"paths":[%q]}`, mock.Root+"Unbekannter Film (2020).ts"), nil)
	if json.Unmarshal(b, &out); out.Plan == nil || out.Fanart || len(out.Items) != 1 || len(out.Items[0].Files) != 2 {
		t.Fatalf("plan without fanart.tv: .nfo and poster only: %s", b)
	}
	box.FS.Put(mock.Root+"Unbekannter Film (2020).nfo", "late")
	if resp, b := e.apply(t, out.Plan.ID); resp.StatusCode == http.StatusOK {
		t.Fatalf("a file appearing after the preview must stop the plan: %s", b)
	}
	if _, err := box.FS.ReadFile(mock.Root + "Unbekannter Film (2020)-poster.png"); err == nil {
		t.Error("nothing may be written from a stale plan")
	}
}
