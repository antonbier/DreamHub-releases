package api_test

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/dmi"
)

// Local metadata works without a TMDB key and with online enrichment off: what DreamMediaInfo knows answers the
// web interface's lookup, the rest is empty; switching the plugin data off ends it. (docs/PLAN_METADATA_SOURCES.md,
// addition 1: acceptance criterion with regression tests.)
func TestEnrich_LocalMetadataWithoutAKey(t *testing.T) {
	p := filepath.Join(t.TempDir(), "dreammediainfo.db")
	db, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	db.Exec(`CREATE TABLE media_cache (id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT UNIQUE, title TEXT, type TEXT, data TEXT, ts INTEGER)`)
	db.Exec(`INSERT INTO media_cache (key, title, type, data, ts) VALUES ('nur im plugin_tv', 'Nur im Plugin', 'tv', '{"id":4242,"name":"Nur im Plugin","overview":"vom Plugin","first_air_date":"2001-01-01","vote_average":7.5}', 1)`)
	db.Close()
	testDMI = &dmi.Reader{Path: p}
	defer func() { testDMI = nil }()
	e := newEnv(t)

	lookup := func() (bool, []map[string]any) {
		resp, b := e.do(t, "POST", "/api/v1/enrich/lookup", `{"items":[{"title":"Nur im Plugin","kind":"tv"},{"title":"Unbekannt"}]}`, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%d %s", resp.StatusCode, b)
		}
		var out struct {
			Enabled bool             `json:"enabled"`
			Results []map[string]any `json:"results"`
		}
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		return out.Enabled, out.Results
	}
	// No key, online enrichment at its default: the plugin answers, nothing is asked outside.
	on, rs := lookup()
	if !on || len(rs) != 2 || rs[0] == nil || rs[0]["overview"] != "vom Plugin" || rs[1] != nil {
		t.Fatalf("no key: enabled=%v results=%v", on, rs)
	}
	if rs[0]["poster"] != nil && rs[0]["poster"] != "" {
		t.Errorf("the plugin has no picture address to give: %v", rs[0]["poster"])
	}
	// Online enrichment switched off as well: still the plugin.
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"tmdb.enrich":false}}`, nil)
	if on, rs := lookup(); !on || rs[0] == nil {
		t.Errorf("enrichment off: %v %v", on, rs)
	}
	// The plugin data switched off: nothing, and "enabled" says so.
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"library.pluginData":false}}`, nil)
	resp, b := e.do(t, "POST", "/api/v1/enrich/lookup", `{"items":[{"title":"Nur im Plugin","kind":"tv"}]}`, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), `"enabled":false`) || !strings.Contains(string(b), `[null]`) {
		t.Errorf("plugin data off: %d %s", resp.StatusCode, b)
	}
}

// What goes out to TMDB is counted and shown beside the library's numbers (no titles): a stored answer does not
// count, a new question does.
func TestLibraryBoxShowsWhatWentOutToTMDB(t *testing.T) {
	e := newEnv(t)
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"tmdb.apiKey":"k-1234567890"}}`, nil)
	outside := func() map[string]int {
		_, b := e.do(t, "GET", "/api/v1/library/box", "", nil)
		var v struct {
			Outside map[string]int `json:"outside"`
		}
		if err := json.Unmarshal(b, &v); err != nil || v.Outside == nil {
			t.Fatalf("no outside block: %s", b)
		}
		return v.Outside
	}
	before := outside()["search"]
	body := `{"items":[{"title":"Ein ganz neuer Titel","kind":"tv"}]}`
	e.do(t, "POST", "/api/v1/enrich/lookup", body, nil)
	cold := outside()["search"]
	e.do(t, "POST", "/api/v1/enrich/lookup", body, nil)
	warm := outside()["search"]
	if cold <= before {
		t.Errorf("a new question goes out: %d -> %d", before, cold)
	}
	if warm != cold {
		t.Errorf("the same question again is answered from the stored answer: %d -> %d", cold, warm)
	}
}

// A DreamMediaInfo file that is damaged is not a source: the lookup says "not enabled", not "enabled, nothing".
func TestEnrich_ADamagedPluginFileIsNotASource(t *testing.T) {
	p := filepath.Join(t.TempDir(), "dreammediainfo.db")
	if err := os.WriteFile(p, []byte("this is not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	testDMI = &dmi.Reader{Path: p}
	defer func() { testDMI = nil }()
	e := newEnv(t)
	resp, b := e.do(t, "POST", "/api/v1/enrich/lookup", `{"items":[{"title":"Tatort","kind":"tv"}]}`, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), `"enabled":false`) {
		t.Errorf("%d %s", resp.StatusCode, b)
	}
}

// A DreamMediaInfo file with another layout of the table is not a source either.
func TestEnrich_APluginFileWithAnotherLayoutIsNotASource(t *testing.T) {
	p := filepath.Join(t.TempDir(), "dreammediainfo.db")
	db, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	db.Exec(`CREATE TABLE media_cache (id INTEGER PRIMARY KEY, name TEXT)`) // a table of that name, other columns
	db.Close()
	testDMI = &dmi.Reader{Path: p}
	defer func() { testDMI = nil }()
	e := newEnv(t)
	_, b := e.do(t, "POST", "/api/v1/enrich/lookup", `{"items":[{"title":"Tatort","kind":"tv"}]}`, nil)
	if !strings.Contains(string(b), `"enabled":false`) {
		t.Errorf("%s", b)
	}
}
