package extdecl

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

const listManifest = `{
  "manifest": 1, "id": "todo", "name": "To do", "hosts": ["nas.lan"],
  "sources": [{"id": "items", "http": {"url": "http://nas.lan/api/todo"}, "every": 300,
    "rows": {"items": "$.results", "title": "$.title", "line": "$.status"}}],
  "tv": {"title": {"en": "To do"}, "icon": "list", "block": "list", "source": "items"}
}`

const valuesManifest = `{
  "manifest": 1, "id": "plugs", "name": "Plug", "hosts": ["plug.lan"],
  "sources": [{"id": "power", "http": {"url": "http://plug.lan/status"}, "every": 30, "pick": {"watts": "$.apower", "volts": "$.voltage"}}],
  "tv": {"title": {"en": "Power"}, "block": "values", "source": "power",
    "measures": [{"label": "Power", "source": "power.watts", "unit": "W"}, {"label": "Voltage", "source": "power.volts", "unit": "V"}]}
}`

func TestParse_ListAndValuesPages(t *testing.T) {
	m, err := Parse([]byte(listManifest), nil)
	if err != nil {
		t.Fatal(err)
	}
	if m.TV.Block != "list" || m.Sources[0].Rows == nil || m.Sources[0].Rows.Title != "$.title" {
		t.Fatalf("list: %+v", m)
	}
	m, err = Parse([]byte(valuesManifest), nil)
	if err != nil || m.TV.Block != "values" || len(m.TV.Measures) != 2 {
		t.Fatalf("values: %v %+v", err, m)
	}
}

func TestParse_ListAndValuesRefused(t *testing.T) {
	for name, tc := range map[string]struct{ raw, old, new, want string }{
		"list without rows":       {listManifest, `"rows": {"items": "$.results", "title": "$.title", "line": "$.status"}`, `"pick": {"a": "$.a"}`, "$.tv.source"},
		"rows on text":            {listManifest, `"every": 300,`, `"every": 300, "format": "text",`, "$.sources[0].rows"},
		"bad rows path":           {listManifest, `"$.results"`, `"results"`, "$.sources[0].rows.items"},
		"unknown rows key":        {listManifest, `"line": "$.status"`, `"line": "$.status", "x": 1`, "$.sources[0].rows.x"},
		"values without measures": {valuesManifest, `"measures": [{"label": "Power", "source": "power.watts", "unit": "W"}, {"label": "Voltage", "source": "power.volts", "unit": "V"}]`, `"start": true`, "$.tv.measures"},
		"measure of no field":     {valuesManifest, `power.watts`, `power.nope`, "$.tv.measures[0].source"},
		"measures on a list":      {listManifest, `"source": "items"}`, `"source": "items", "measures": [{"label": "A", "source": "items.x"}]}`, "$.tv.measures"},
	} {
		raw := strings.Replace(tc.raw, tc.old, tc.new, 1)
		found := false
		for _, i := range issues(t, raw) {
			if strings.HasPrefix(i.Path, tc.want) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: want an issue at %s, got %+v", name, tc.want, issues(t, raw))
		}
	}
}

func TestRowFields(t *testing.T) {
	var doc any
	body := `{"results": [{"title": "Milk  and\n eggs", "status": "open"}, {"title": "", "status": "x"}, {"title": 42}, {"status": "no title"}]}`
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)
	}
	rows := rowFields(doc, RowsSpec{Items: "$.results", Title: "$.title", Line: "$.status"})
	if len(rows) != 2 {
		t.Fatalf("rows: %+v", rows)
	}
	first := rows[0].(map[string]any)
	if first["title"] != "Milk and eggs" || first["line"] != "open" {
		t.Errorf("first: %+v", first)
	}
	if rowFields(doc, RowsSpec{Items: "$.nothing", Title: "$.title"}) == nil {
		t.Error("an absent array gives an empty list, not nil")
	}
	long := `{"r": [` + strings.Repeat(`{"t":"x"},`, 60) + `{"t":"x"}]}`
	_ = json.Unmarshal([]byte(long), &doc)
	if n := len(rowFields(doc, RowsSpec{Items: "$.r", Title: "$.t"})); n != MaxRows {
		t.Errorf("kept %d rows, want %d", n, MaxRows)
	}
}

// The examples in the docs stay valid.
func TestParse_TVExamples(t *testing.T) {
	for _, f := range []string{"tv-list.json", "tv-values.json", "weather.json", "weather.de.json", "weather.it.json", "shelly.json", "shelly.de.json", "shelly.it.json", "homeassistant.json", "homeassistant.de.json", "homeassistant.it.json"} {
		raw, err := os.ReadFile("../../../docs/examples/" + f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Parse(raw, nil); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}
