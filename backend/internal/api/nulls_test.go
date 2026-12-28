package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"
)

// Every GET the API documents that needs no ids or parameters, called on the
// mock box: a list must be [] and never null — the web UI reads `.length` of
// what it gets (a null search result once left the page blank).
func TestGETs_NeverAnswerNullWhereAListBelongs(t *testing.T) {
	e := newEnv(t)
	_, spec := e.do(t, "GET", "/api/v1/openapi.json", "", nil)
	var doc struct {
		Paths map[string]map[string]struct {
			Parameters []struct {
				Required bool   `json:"required"`
				In       string `json:"in"`
			} `json:"parameters"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(spec, &doc); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for p, ops := range doc.Paths {
		get, ok := ops["get"]
		if !ok || strings.Contains(p, "{") {
			continue
		}
		needsQuery := false
		for _, par := range get.Parameters {
			needsQuery = needsQuery || par.Required
		}
		if !needsQuery {
			paths = append(paths, p)
		}
	}
	// Endpoints that need a parameter, asked in a way that finds nothing.
	paths = append(paths, "/api/v1/search?q=zzqqxx")
	sort.Strings(paths)
	t.Logf("%d GET endpoints", len(paths))
	if len(paths) < 10 {
		t.Fatalf("only %d paths found in the spec — is it still read right?", len(paths))
	}
	for _, p := range paths {
		resp, body := e.do(t, "GET", p, "", nil)
		if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "json") {
			continue // needs a service the mock does not have, or is not JSON
		}
		var v any
		if json.Unmarshal(body, &v) != nil {
			continue
		}
		for _, at := range nullsIn(v, "") {
			if !allowedNull(p, at) {
				t.Errorf("GET %s: null at %s — a list must be [] (or the field omitted)", p, at)
			}
		}
	}
}

// nullsIn lists the JSON paths of every null in v.
func nullsIn(v any, at string) []string {
	var out []string
	switch x := v.(type) {
	case nil:
		out = append(out, at)
	case map[string]any:
		for k, c := range x {
			out = append(out, nullsIn(c, at+"."+k)...)
		}
	case []any:
		for i, c := range x {
			out = append(out, nullsIn(c, fmt.Sprintf("%s[%d]", at, i))...)
		}
	}
	return out
}

// allowedNull: nulls that mean "no value" for a single thing, not "no items".
func allowedNull(path, at string) bool {
	last := at[strings.LastIndex(at, ".")+1:]
	last = strings.TrimSuffix(last, "]")
	for _, ok := range []string{"readAt", "last", "next", "error", "current", "ratings", "logo", "cover", "version", "lastRun", "at", "until", "recording", "now"} {
		if last == ok {
			return true
		}
	}
	return false
}
