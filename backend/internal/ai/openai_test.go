package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fakeOpenAI(t *testing.T, content string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			t.Errorf("expected the API key as a Bearer token, got %q", r.Header.Get("Authorization"))
		}
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}}}})
		w.Write(b)
	}))
}

func TestRecommend_GroundsPicksInTheGivenItems(t *testing.T) {
	srv := fakeOpenAI(t, `{"picks":[{"index":1,"reason":"Great cast."},{"index":0,"reason":"Timely."}]}`)
	defer srv.Close()

	c := &TaskClient{}
	cfg := Config{Provider: ProviderOpenAI, APIKey: "sk-test", BaseURL: srv.URL, HTTP: srv.Client()}
	items := []EPGItem{
		{Title: "News", ServiceReference: "ref1", ServiceName: "Chan1", Start: 100, Duration: 60},
		{Title: "Drama", ServiceReference: "ref2", ServiceName: "Chan2", Start: 200, Duration: 120},
	}
	recs, err := c.Recommend(context.Background(), cfg, items, Taste{})
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 || recs[0].Title != "Drama" || recs[0].ServiceReference != "ref2" || recs[1].Title != "News" {
		t.Fatalf("recommendations must be built from the original items at the picked index, got %+v", recs)
	}
	if recs[0].Reason != "Great cast." {
		t.Errorf("expected the model's reason to be kept, got %q", recs[0].Reason)
	}
}

func TestRecommend_DropsOutOfRangeIndices(t *testing.T) {
	// A hallucinated or malformed index must never surface as a
	// recommendation — it would create a real timer for the wrong program.
	srv := fakeOpenAI(t, `{"picks":[{"index":5,"reason":"nonexistent"},{"index":-1,"reason":"nonexistent"},{"index":0,"reason":"real"}]}`)
	defer srv.Close()

	c := &TaskClient{}
	cfg := Config{Provider: ProviderOpenAI, APIKey: "sk-test", BaseURL: srv.URL, HTTP: srv.Client()}
	items := []EPGItem{{Title: "Only item", ServiceReference: "ref1", ServiceName: "Chan1", Start: 100, Duration: 60}}
	recs, err := c.Recommend(context.Background(), cfg, items, Taste{})
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].Title != "Only item" || recs[0].Reason != "real" {
		t.Fatalf("expected only the in-range pick to survive, got %+v", recs)
	}
}

func TestRecommend_NoAPIKey(t *testing.T) {
	c := &TaskClient{}
	if _, err := c.Recommend(context.Background(), Config{Provider: ProviderOpenAI}, []EPGItem{{Title: "x"}}, Taste{}); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("expected ErrNotConfigured, got %v", err)
	}
}

func TestRecommend_NoItemsIsNotAnError(t *testing.T) {
	c := &TaskClient{}
	recs, err := c.Recommend(context.Background(), Config{Provider: ProviderOpenAI, APIKey: "sk-test"}, nil, Taste{})
	if err != nil || recs != nil {
		t.Errorf("expected (nil, nil) for an empty candidate list, got (%v, %v)", recs, err)
	}
}

func TestSuggestName_ValidatesTheAnswer(t *testing.T) {
	answer := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": answer}}}})
		w.Write(b)
	}))
	defer srv.Close()
	c := &TaskClient{}
	cfg := Config{Provider: ProviderOpenAI, APIKey: "sk-test", BaseURL: srv.URL, HTTP: srv.Client()}
	in := NameInput{FileName: "20260923 1932 - RTL - HFA.ts", Title: "HFA"}

	answer = `{"title":"Hafenallee","year":0,"season":0,"episode":8614,"episodeTitle":"Trugbild"}`
	f, err := c.SuggestName(context.Background(), cfg, in)
	if err != nil || f.Title != "Hafenallee" || f.Episode != 8614 {
		t.Fatalf("valid answer: %+v, %v", f, err)
	}
	for _, bad := range []string{`{"title":""}`, `{"title":"X","year":20}`, `not json`} {
		answer = bad
		if _, err := c.SuggestName(context.Background(), cfg, in); !errors.Is(err, ErrInvalidAnswer) {
			t.Errorf("%s: want ErrInvalidAnswer, got %v", bad, err)
		}
	}
}

func TestSuggestNames_OneCallDropsWhatDoesNotPassValidation(t *testing.T) {
	calls := 0
	var sent string
	answer := `{"answers":[` +
		`{"index":0,"title":"Bones","season":3,"episode":7,"episodeTitle":"Der Mann im Keller","reason":"Folge 7 in Staffel 3"},` +
		`{"index":1,"title":"","reason":"empty title"},` +
		`{"index":7,"title":"Out of range","reason":"x"},` +
		`{"index":0,"title":"Twice","reason":"x"},` +
		`{"index":2,"title":"X","year":20,"reason":"bad year"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		sent = req.Messages[len(req.Messages)-1].Content
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": answer}}}})
		w.Write(b)
	}))
	defer srv.Close()
	c := &TaskClient{}
	cfg := Config{Provider: ProviderOpenAI, APIKey: "sk-test", BaseURL: srv.URL, HTTP: srv.Client()}
	in := []NameInput{{Title: "Bones", Candidates: []string{"S03E07 Der Mann im Keller"}}, {Title: "B"}, {Title: "C"}}

	out, err := c.SuggestNames(context.Background(), cfg, in)
	if err != nil || calls != 1 || len(out) != 1 || out[0].Index != 0 || out[0].Fields.Episode != 7 || out[0].Reason != "Folge 7 in Staffel 3" {
		t.Fatalf("%+v %v (%d calls)", out, err, calls)
	}
	if !strings.Contains(sent, "S03E07 Der Mann im Keller") {
		t.Errorf("the candidates must reach the model: %s", sent)
	}
	answer = `not json`
	if _, err := c.SuggestNames(context.Background(), cfg, in); !errors.Is(err, ErrInvalidAnswer) {
		t.Errorf("want ErrInvalidAnswer, got %v", err)
	}
	if out, err := c.SuggestNames(context.Background(), cfg, nil); out != nil || err != nil || calls != 2 {
		t.Errorf("no rows, no call: %v %v %d", out, err, calls)
	}
}

func TestRecommend_SendsTheTasteOnlyWhenThereIsOne(t *testing.T) {
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		bodies = append(bodies, req.Messages[len(req.Messages)-1].Content)
		io.WriteString(w, `{"choices":[{"message":{"content":"{\"picks\":[]}"}}]}`)
	}))
	defer srv.Close()
	c := &TaskClient{}
	cfg := Config{Provider: ProviderOpenAI, APIKey: "sk-test", BaseURL: srv.URL, HTTP: srv.Client()}
	items := []EPGItem{{Title: "Polizeiruf 110", ServiceReference: "ref1", ServiceName: "Das Erste HD", Start: 100, Duration: 5400}}

	if _, err := c.Recommend(context.Background(), cfg, items, Taste{Series: []string{"Tatort"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Recommend(context.Background(), cfg, items, Taste{}); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 2 || !strings.Contains(bodies[0], `"taste":{"series":["Tatort"]}`) || !strings.Contains(bodies[0], `"candidates":[`) {
		t.Errorf("expected candidates plus the taste, got %q", bodies)
	}
	if strings.Contains(bodies[1], `"taste"`) {
		t.Errorf("an empty taste must not be sent at all, got %q", bodies[1])
	}
}

func TestRecommend_ReadsFencedJSONAndGoesThroughAnyProvider(t *testing.T) {
	// Chat has no JSON mode; a model that wraps its answer in a code fence
	// must still be understood.
	srv := fakeOpenAI(t, "Sure!\n```json\n{\"picks\":[{\"index\":0,\"reason\":\"fits\"}]}\n```")
	defer srv.Close()
	items := []EPGItem{{Title: "Only", ServiceReference: "r", ServiceName: "C", Start: 1, Duration: 60}}
	recs, err := (&TaskClient{}).Recommend(context.Background(), Config{Provider: ProviderOpenAI, APIKey: "sk-test", BaseURL: srv.URL, HTTP: srv.Client()}, items, Taste{})
	if err != nil || len(recs) != 1 || recs[0].Reason != "fits" {
		t.Fatalf("%+v %v", recs, err)
	}

	// The same task through Claude: Recommendations use the one provider.
	var gotKey string
	claude := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		io.WriteString(w, `{"content":[{"type":"text","text":"{\"picks\":[{\"index\":0,\"reason\":\"via claude\"}]}"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":4}}`)
	}))
	defer claude.Close()
	recs, err = (&TaskClient{}).Recommend(context.Background(), Config{Provider: ProviderClaude, APIKey: "ak-test", BaseURL: claude.URL, HTTP: claude.Client()}, items, Taste{})
	if err != nil || len(recs) != 1 || recs[0].Reason != "via claude" || gotKey != "ak-test" {
		t.Fatalf("%+v %v key %q", recs, err, gotKey)
	}
}

func TestTaskClient_WrapMetersTheCall(t *testing.T) {
	srv := fakeOpenAI(t, `{"picks":[]}`)
	defer srv.Close()
	wrapped := 0
	c := &TaskClient{Wrap: func(ch Chat) Chat { wrapped++; return ch }}
	cfg := Config{Provider: ProviderOpenAI, APIKey: "sk-test", BaseURL: srv.URL, HTTP: srv.Client()}
	if _, err := c.Recommend(context.Background(), cfg, []EPGItem{{Title: "x"}}, Taste{}); err != nil || wrapped != 1 {
		t.Fatalf("wrapped %d err %v", wrapped, err)
	}
}
