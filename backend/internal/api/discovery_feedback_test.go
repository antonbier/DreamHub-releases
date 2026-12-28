package api_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

const feedbackBouquet = `1:7:1:0:0:0:0:0:0:0:FROM BOUQUET "userbouquet.favourites.tv" ORDER BY bouquet`

func recTitles(t *testing.T, b []byte) []string {
	t.Helper()
	var out struct {
		Recommendations []struct {
			Title string `json:"title"`
		} `json:"recommendations"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("bad body %s: %v", b, err)
	}
	var titles []string
	for _, r := range out.Recommendations {
		titles = append(titles, r.Title)
	}
	return titles
}

func TestDiscovery_NotForMeIsRememberedAndHidesTheTitle(t *testing.T) {
	e := newEnv(t)
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"ai.openai.apiKey":"sk-test-1234"}}`, nil)
	body := `{"bouquet":` + strconv.Quote(feedbackBouquet) + `}`

	_, b := e.do(t, "POST", "/api/v1/discovery/recommendations", body, nil)
	first := recTitles(t, b)
	if len(first) == 0 {
		t.Fatalf("the mock should propose something: %s", b)
	}

	resp, b := e.do(t, "POST", "/api/v1/discovery/feedback", `{"title":`+strconv.Quote(first[0])+`}`, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, b)
	}
	// Idempotent.
	if resp, b = e.do(t, "POST", "/api/v1/discovery/feedback", `{"title":`+strconv.Quote(first[0])+`}`, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("second add: %d %s", resp.StatusCode, b)
	}

	_, b = e.do(t, "GET", "/api/v1/discovery/feedback", "", nil)
	var list struct {
		NotForMe []struct{ Title string } `json:"notForMe"`
	}
	json.Unmarshal(b, &list)
	if len(list.NotForMe) != 1 {
		t.Fatalf("expected the title once, got %s", b)
	}

	// The saved set no longer shows it, and a new generation does not propose it.
	_, b = e.do(t, "GET", "/api/v1/discovery/recommendations", "", nil)
	var saved struct {
		Saved struct {
			Recommendations []struct{ Title string } `json:"recommendations"`
		} `json:"saved"`
	}
	json.Unmarshal(b, &saved)
	for _, r := range saved.Saved.Recommendations {
		if r.Title == first[0] {
			t.Errorf("saved picks must hide a not-for-me title: %s", b)
		}
	}
	_, b = e.do(t, "POST", "/api/v1/discovery/recommendations", body, nil)
	for _, title := range recTitles(t, b) {
		if title == first[0] {
			t.Errorf("a not-for-me title must not be proposed again: %s", b)
		}
	}

	// Removing it brings it back.
	resp, _ = e.do(t, "DELETE", "/api/v1/discovery/feedback?title="+url.QueryEscape(first[0]), "", nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", resp.StatusCode)
	}
	_, b = e.do(t, "GET", "/api/v1/discovery/feedback", "", nil)
	if strings.Contains(string(b), first[0]) {
		t.Errorf("removed title still listed: %s", b)
	}
}

func TestDiscovery_NotForMeCoversEveryEpisodeOfASeries(t *testing.T) {
	e := newEnv(t)
	e.do(t, "POST", "/api/v1/discovery/feedback", `{"title":"Tatort: Der Tote im Wald"}`, nil)
	_, b := e.do(t, "GET", "/api/v1/discovery/feedback", "", nil)
	if !strings.Contains(string(b), `"Tatort"`) || strings.Contains(string(b), "Wald") {
		t.Errorf("expected the series part only: %s", b)
	}
}

func TestDiscovery_NotForMeRejectsEmptyTitle(t *testing.T) {
	e := newEnv(t)
	resp, _ := e.do(t, "POST", "/api/v1/discovery/feedback", `{"title":"  "}`, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", resp.StatusCode)
	}
}

func TestDiscovery_ContinueNeedsNoAIAndListsFollowedSeries(t *testing.T) {
	e := newEnv(t) // no AI key set
	resp, b := e.do(t, "GET", "/api/v1/discovery/continue?bouquet="+url.QueryEscape(feedbackBouquet), "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 without an AI key, got %d: %s", resp.StatusCode, b)
	}
	var out struct {
		Items []struct {
			Title  string `json:"title"`
			Source string `json:"source"`
			Start  int64  `json:"start"`
		} `json:"items"`
	}
	if err := json.Unmarshal(b, &out); err != nil || out.Items == nil {
		t.Fatalf("expected an items array: %s", b)
	}
	if len(out.Items) == 0 {
		t.Fatalf("the mock box has followed and recorded series on air: %s", b)
	}
	for i, it := range out.Items {
		if it.Source != "followed" && it.Source != "recorded" {
			t.Errorf("bad source: %+v", it)
		}
		if i > 0 && it.Start < out.Items[i-1].Start {
			t.Errorf("not in time order: %s", b)
		}
	}
	// Hidden titles drop out.
	if len(out.Items) > 0 {
		e.do(t, "POST", "/api/v1/discovery/feedback", `{"title":`+strconv.Quote(out.Items[0].Title)+`}`, nil)
		_, b2 := e.do(t, "GET", "/api/v1/discovery/continue?bouquet="+url.QueryEscape(feedbackBouquet), "", nil)
		var again struct {
			Items []struct{ Title string } `json:"items"`
		}
		json.Unmarshal(b2, &again)
		for _, it := range again.Items {
			if it.Title == out.Items[0].Title {
				t.Errorf("hidden series still listed: %s", b2)
			}
		}
	}
	if resp, _ = e.do(t, "GET", "/api/v1/discovery/continue", "", nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bouquet is required, got %d", resp.StatusCode)
	}
}

func TestDiscovery_NotForMeAgainAtTheCapStaysIdempotent(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 200; i++ {
		resp, b := e.do(t, "POST", "/api/v1/discovery/feedback", `{"title":"Show `+strconv.Itoa(i)+`"}`, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("add %d: %d %s", i, resp.StatusCode, b)
		}
	}
	// A title that is already hidden is not "one too many".
	if resp, b := e.do(t, "POST", "/api/v1/discovery/feedback", `{"title":"Show 7"}`, nil); resp.StatusCode != http.StatusOK {
		t.Errorf("hiding an already hidden title at the cap: %d %s", resp.StatusCode, b)
	}
	// A new one is refused.
	if resp, b := e.do(t, "POST", "/api/v1/discovery/feedback", `{"title":"Show 200"}`, nil); resp.StatusCode != http.StatusConflict {
		t.Errorf("a 201st title: %d %s", resp.StatusCode, b)
	}
}
