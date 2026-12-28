package api_test

import (
	"encoding/json"
	"net/http"
	"testing"

	atmock "github.com/antonbier/DreamHub/backend/internal/autotimer/mock"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

type schemePreview struct {
	Errors  map[string]string `json:"errors"`
	Presets []struct {
		ID            string `json:"id"`
		FolderEpisode string `json:"folderEpisode"`
	} `json:"presets"`
	Examples []struct {
		Kind, After, Folder string
	} `json:"examples"`
	Available bool `json:"available"`
	Samples   []struct {
		Path, Kind, Before, After, Folder string
	} `json:"samples"`
}

func (e *env) schemePreview(t *testing.T, body string) schemePreview {
	t.Helper()
	resp, b := e.do(t, "POST", "/api/v1/media/naming/preview", body, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preview: %d %s", resp.StatusCode, b)
	}
	var out schemePreview
	json.Unmarshal(b, &out)
	return out
}

const plexScheme = `{"movie":"{title}[ ({year})]","episode":"{title} - s{season:02}e{episode:02}[ - {episodeTitle}]","folderMovie":"{title}[ ({year})][ {tmdbId}]","folderEpisode":"{title}[ ({year})][ {tvdbId}]/Season {season:02}"}`

func TestMedia_SchemePreviewOverRealRecordings(t *testing.T) {
	box := mock.New()
	put := func(base, title, desc, when string) {
		box.FS.Put(mock.Root+base+".ts", "recording")
		box.FS.Put(mock.Root+base+".ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\n"+title+"\n"+desc+"\n"+when+"\n")
	}
	// The newest recordings on the box (2030), so they are the ones shown.
	put("20300105 2015 - RTL - Bones", "Bones", "S03E07 - Der Mann im Keller", "1893874500")
	put("20300104 2015 - RTL - Bones", "Bones", "S03E06", "1893788100")
	put("20300103 2015 - ARD - Heat", "Heat (1995)", "", "1893701700")
	e := newEnvWith(t, box)

	out := e.schemePreview(t, plexScheme)
	if len(out.Errors) != 0 || !out.Available || len(out.Samples) != 5 {
		t.Fatalf("five samples, no errors: %+v", out)
	}
	if s := out.Samples[0]; s.Kind != "episode" || s.Before != "20300105 2015 - RTL - Bones" || s.After != "Bones - s03e07 - Der Mann im Keller" || s.Folder != "Bones/Season 03" {
		t.Errorf("the newest recording first, named by the typed scheme (no TMDB facts): %+v", s)
	}
	heat := false
	for _, s := range out.Samples {
		heat = heat || (s.Before == "20300103 2015 - ARD - Heat" && s.Kind == "movie" && s.Folder == "Heat (1995)")
	}
	if !heat {
		t.Errorf("the film is among the samples, by the film schemes: %+v", out.Samples)
	}
	if len(out.Examples) != 2 || out.Examples[0].Folder != "Bones (2005) {tvdb-75682}/Season 03" || out.Examples[1].Folder != "Heat (1995) {tmdb-949}" {
		t.Errorf("examples show every placeholder: %+v", out.Examples)
	}
	if len(out.Presets) != 5 || out.Presets[3].ID != "kodi" || out.Presets[3].FolderEpisode != "{title}[ ({year})]/Season {season:02}" {
		t.Errorf("presets come from the backend: %+v", out.Presets)
	}

	// While typing: what is wrong is said per scheme, the rest still renders.
	out = e.schemePreview(t, `{"movie":"{year}","episode":"{title} {episode","folderMovie":"../x","folderEpisode":""}`)
	if out.Errors["movie"] != "template_no_title" || out.Errors["episode"] != "template_syntax" || out.Errors["folderMovie"] != "template_folder" || out.Errors["folderEpisode"] != "" {
		t.Errorf("errors per scheme: %+v", out.Errors)
	}
	if out.Samples[0].After != "Bones - S03E07 - Der Mann im Keller" || out.Samples[0].Folder != "" {
		t.Errorf("a wrong scheme previews as the default, as a rename would: %+v", out.Samples[0])
	}

	// Nothing was renamed.
	if _, err := box.FS.Lstat(mock.Root + "20300105 2015 - RTL - Bones.ts"); err != nil {
		t.Error("the preview must not touch files")
	}
	if resp, _ := e.do(t, "POST", "/api/v1/media/naming/preview", `[]`, nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("a wrong body: %d", resp.StatusCode)
	}
}

func TestMedia_SchemePreviewOffTheBox(t *testing.T) {
	e := newEnvWithOptions(t, mock.New(), atmock.New(), nil)
	out := e.schemePreview(t, plexScheme)
	if out.Available || len(out.Samples) != 0 || len(out.Examples) != 2 || len(out.Presets) != 5 {
		t.Fatalf("off the box: the examples and presets, no samples: %+v", out)
	}
}
