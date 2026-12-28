package api_test

import (
	"encoding/json"
	"testing"
)

func TestHelp_ServesTheGuideInTheAskedLanguage(t *testing.T) {
	e := newEnv(t)
	for lang, want := range map[string]string{"de": "de", "en": "en", "it": "en", "": "en"} {
		resp, b := e.do(t, "GET", "/api/v1/help?lang="+lang, "", nil)
		if resp.StatusCode != 200 {
			t.Fatalf("lang %q: %d %s", lang, resp.StatusCode, b)
		}
		var g struct {
			Lang     string `json:"lang"`
			Chapters []struct {
				ID       string                             `json:"id"`
				Sections []struct{ ID, Title, Body string } `json:"sections"`
			} `json:"chapters"`
		}
		if err := json.Unmarshal(b, &g); err != nil {
			t.Fatal(err)
		}
		if g.Lang != want || len(g.Chapters) != 7 || len(g.Chapters[2].Sections) < 10 {
			t.Errorf("lang %q: got lang %q, %d chapters", lang, g.Lang, len(g.Chapters))
		}
	}
}
