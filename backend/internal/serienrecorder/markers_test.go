package serienrecorder_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/serienrecorder"
	"github.com/antonbier/DreamHub/backend/internal/serienrecorder/mock"
)

func TestSetActiveTogglesOnlyWhenTheStateDiffers(t *testing.T) {
	ctx := context.Background()
	c := mock.New()
	// Already active: asking for active sends nothing.
	changed, err := serienrecorder.SetActive(ctx, c, "tatort", true)
	if err != nil || changed || c.Calls["toggle"] != 0 {
		t.Fatalf("no-op: changed=%v err=%v calls=%v", changed, err, c.Calls)
	}
	changed, err = serienrecorder.SetActive(ctx, c, "tatort", false)
	if err != nil || !changed || c.Calls["toggle"] != 1 {
		t.Fatalf("pause: changed=%v err=%v calls=%v", changed, err, c.Calls)
	}
	ms, _ := c.Markers(ctx)
	if m, _ := serienrecorder.FindMarker(ms, "tatort"); m.Active {
		t.Fatal("marker should be paused")
	}
	// Paused again: no second toggle.
	if changed, _ := serienrecorder.SetActive(ctx, c, "tatort", false); changed || c.Calls["toggle"] != 1 {
		t.Fatalf("second pause toggled: %v", c.Calls)
	}
	if changed, err := serienrecorder.SetActive(ctx, c, "tatort", true); err != nil || !changed {
		t.Fatalf("resume: %v %v", changed, err)
	}
}

func TestSetActiveUnknownSeriesNeverCallsThePlugin(t *testing.T) {
	c := mock.New()
	_, err := serienrecorder.SetActive(context.Background(), c, "nope", false)
	if !errors.Is(err, serienrecorder.ErrUnknownMarker) || c.Calls["toggle"] != 0 {
		t.Fatalf("err=%v calls=%v", err, c.Calls)
	}
}

func TestWritesRefuseUnknownAPIVersion(t *testing.T) {
	c := mock.New()
	c.APIVersion = "2.13"
	ctx := context.Background()
	if _, err := serienrecorder.SetActive(ctx, c, "tatort", false); !errors.Is(err, serienrecorder.ErrUnsupportedAPI) {
		t.Fatalf("set: %v", err)
	}
	if err := serienrecorder.Create(ctx, c, serienrecorder.NewMarker{FSID: "x", Name: "X"}); !errors.Is(err, serienrecorder.ErrUnsupportedAPI) {
		t.Fatalf("create: %v", err)
	}
	if err := serienrecorder.Remove(ctx, c, serienrecorder.DeleteMarker{FSID: "tatort"}); !errors.Is(err, serienrecorder.ErrUnsupportedAPI) {
		t.Fatalf("remove: %v", err)
	}
	if len(c.Calls) != 0 {
		t.Fatalf("a write was sent: %v", c.Calls)
	}
}

func TestCreateAndRemoveVerify(t *testing.T) {
	ctx := context.Background()
	c := mock.New()
	n := serienrecorder.NewMarker{WLID: "99", Name: "Neue Serie", Info: "D 2026-", FSID: "neue-serie"}
	if err := serienrecorder.Create(ctx, c, n); err != nil {
		t.Fatal(err)
	}
	if err := serienrecorder.Create(ctx, c, n); !errors.Is(err, serienrecorder.ErrRefused) || c.Calls["create"] != 1 {
		t.Fatalf("existing marker: %v %v", err, c.Calls)
	}
	if err := serienrecorder.Remove(ctx, c, serienrecorder.DeleteMarker{FSID: "neue-serie", Name: "Neue Serie"}); err != nil {
		t.Fatal(err)
	}
	if err := serienrecorder.Remove(ctx, c, serienrecorder.DeleteMarker{FSID: "neue-serie"}); !errors.Is(err, serienrecorder.ErrUnknownMarker) || c.Calls["delete"] != 1 {
		t.Fatalf("gone marker: %v %v", err, c.Calls)
	}
}

// A plugin that says "done" but leaves the marker as it was is caught.
type lying struct{ *mock.Client }

func (l lying) ToggleMarker(context.Context, string) error { return nil }

func TestSetActiveCatchesAnUnverifiedToggle(t *testing.T) {
	_, err := serienrecorder.SetActive(context.Background(), lying{mock.New()}, "tatort", false)
	if !errors.Is(err, serienrecorder.ErrNotVerified) {
		t.Fatalf("err=%v", err)
	}
}

func TestHTTPWriteRoutes(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen = append(seen, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery+" "+string(b))
		if r.URL.Path == "/serienrecorderapi/deletemarker" {
			w.Write([]byte(`{"status":false}`))
			return
		}
		w.Write([]byte(`{"status":true}`))
	}))
	defer srv.Close()
	c := serienrecorder.NewHTTPClient(srv.URL)
	ctx := context.Background()
	if err := c.ToggleMarker(ctx, "a b"); err != nil {
		t.Fatal(err)
	}
	if err := c.CreateMarker(ctx, serienrecorder.NewMarker{WLID: "1", Name: "N", Info: "i", FSID: "n"}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteMarker(ctx, serienrecorder.DeleteMarker{FSID: "n", RemoveTimer: true}); !errors.Is(err, serienrecorder.ErrRefused) {
		t.Fatalf("status false must be ErrRefused: %v", err)
	}
	if seen[0] != "GET /serienrecorderapi/changemarkerstatus?fsid=a+b " {
		t.Errorf("toggle: %q", seen[0])
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(seen[1][len("POST /serienrecorderapi/createmarker? "):]), &body)
	if body["fsid"] != "n" || body["wlid"] != "1" {
		t.Errorf("create body: %q", seen[1])
	}
	if want := `POST /serienrecorderapi/deletemarker? {"fsid":"n","name":"","info":"","removeTimer":true}`; seen[2] != want {
		t.Errorf("delete: %q", seen[2])
	}
	if err := c.ToggleMarker(ctx, ""); !errors.Is(err, serienrecorder.ErrUnknownMarker) || len(seen) != 3 {
		t.Errorf("empty fsid must not be sent: %v", err)
	}
}
