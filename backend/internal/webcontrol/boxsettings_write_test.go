package webcontrol

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"sync"
	"testing"
)

// openWebifSaver is a Solo2 that takes /api/saveconfig and toggles a
// multi-checkbox the way OpenWebif does (checked on the box 2026-10-23).
func openWebifSaver(t *testing.T, reject string) (*HTTPClient, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var calls []string
	slow := map[string]bool{"2": true, "4": true, "8": true}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/web/deviceinfo":
			b, _ := os.ReadFile("../../testdata/fixtures/vti15_deviceinfo.xml")
			w.Write(b)
		case r.URL.Path == "/api/config/usage":
			mu.Lock()
			cur := ""
			for _, v := range []string{"2", "4", "6", "8", "12", "16", "25"} {
				if slow[v] {
					if cur != "" {
						cur += ","
					}
					cur += v
				}
			}
			mu.Unlock()
			w.Write([]byte(`{"configs":[{"path":"config.seek.speeds_slowmotion","description":"x","data":{"type":"multicheckbox","current":[` + cur + `],"choices":[2,4,6,8,12,16,25]}}]}`))
		case r.URL.Path == "/api/saveconfig" && r.Method == http.MethodPost:
			r.ParseForm()
			key, value := r.PostForm.Get("key"), r.PostForm.Get("value")
			mu.Lock()
			calls = append(calls, key+"="+value)
			if key == "config.seek.speeds_slowmotion" {
				slow[value] = !slow[value]
			}
			mu.Unlock()
			if key == reject {
				w.Write([]byte(`{"result": false, "message": "no"}`))
				return
			}
			w.Write([]byte(`{"result": true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return NewHTTPClient(srv.URL), &calls
}

func TestSetConfig_ASingleValueIsPosted(t *testing.T) {
	c, calls := openWebifSaver(t, "")
	ctx := context.Background()
	if !c.CanWriteSettings(ctx) {
		t.Fatal("an OpenWebif box can be changed")
	}
	for _, v := range []any{true, float64(7), "compact"} {
		if err := c.SetConfig(ctx, "usage", "config.usage.x", v); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"config.usage.x=true", "config.usage.x=7", "config.usage.x=compact"}
	if !reflect.DeepEqual(*calls, want) {
		t.Errorf("calls: %v", *calls)
	}
}

func TestSetConfig_AMultiChoiceSendsOnlyTheDifference(t *testing.T) {
	c, calls := openWebifSaver(t, "")
	// from [2 4 8] to [2 16]: 4 and 8 off, 16 on — in number order
	if err := c.SetConfig(context.Background(), "usage", "config.seek.speeds_slowmotion", []any{float64(2), float64(16)}); err != nil {
		t.Fatal(err)
	}
	want := []string{"config.seek.speeds_slowmotion=4", "config.seek.speeds_slowmotion=8", "config.seek.speeds_slowmotion=16"}
	if !reflect.DeepEqual(*calls, want) {
		t.Errorf("calls: %v", *calls)
	}
	// the same again changes nothing
	*calls = nil
	if err := c.SetConfig(context.Background(), "usage", "config.seek.speeds_slowmotion", []any{float64(16), float64(2)}); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 0 {
		t.Errorf("a value already there was toggled: %v", *calls)
	}
}

func TestSetConfig_ARefusalIsAnError(t *testing.T) {
	c, _ := openWebifSaver(t, "config.usage.x")
	err := c.SetConfig(context.Background(), "usage", "config.usage.x", true)
	var rej *RejectedError
	if !errors.As(err, &rej) {
		t.Errorf("err: %v", err)
	}
	if err := c.SetConfig(context.Background(), "../etc", "config.usage.x", true); err == nil {
		t.Error("a section key with a slash was let through")
	}
}

func TestSetConfig_ADreamboxCannotBeChangedYet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/web/deviceinfo" {
			b, err := os.ReadFile("../../testdata/fixtures/deviceinfo.xml")
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	c := NewHTTPClient(srv.URL)
	if c.CanWriteSettings(context.Background()) {
		t.Error("a Dreambox without the plugin route is read-only")
	}
	if err := c.SetConfig(context.Background(), "usage", "config.usage.x", true); !errors.Is(err, ErrReadOnlyBox) {
		t.Errorf("err: %v", err)
	}
}

func TestRestartGUI_OpenWebifTakesAGetOnItsOwnAPI(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/web/deviceinfo":
			b, _ := os.ReadFile("../../testdata/fixtures/vti15_deviceinfo.xml")
			w.Write(b)
		case "/api/powerstate":
			got = r.Method + " " + r.URL.RawQuery
			w.Write([]byte(`{"result": true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	if err := NewHTTPClient(srv.URL).RestartGUI(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got != "GET newstate=3" {
		t.Errorf("call: %q", got)
	}
}

// A Dreambox's plugin takes the change when its switch on the TV is on, and
// the page is read-only while it is off.
func dreamboxSetter(t *testing.T, writes bool) (*HTTPClient, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/web/deviceinfo":
			b, _ := os.ReadFile("../../testdata/fixtures/deviceinfo.xml")
			w.Write(b)
		case r.URL.Path == "/dreamhub/settings/info":
			if writes {
				w.Write([]byte(`{"ok": true, "api": 1, "writes": true}`))
			} else {
				w.Write([]byte(`{"ok": true, "api": 1, "writes": false}`))
			}
		case r.URL.Path == "/dreamhub/settings/set" && r.Method == http.MethodPost:
			r.ParseForm()
			mu.Lock()
			calls = append(calls, r.PostForm.Get("store")+" "+r.PostForm.Get("path")+"="+r.PostForm.Get("value")+" hdr="+r.Header.Get("X-Dreamhub-Request"))
			mu.Unlock()
			if r.PostForm.Get("value") == `"bad"` {
				w.Write([]byte(`{"ok": false, "error": "invalid_value", "message": "not one of the choices"}`))
				return
			}
			w.Write([]byte(`{"ok": true, "value": 1, "saved": true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return NewHTTPClient(srv.URL), &calls
}

func TestDreambox_SetConfigThroughThePlugin(t *testing.T) {
	ctx := context.Background()
	c, calls := dreamboxSetter(t, true)
	if !c.CanWriteSettings(ctx) {
		t.Fatal("the plugin's switch is on: the box can be changed")
	}
	if err := c.SetConfig(ctx, "tree.settings.plugins.demo", "config.plugins.demo.n", 8); err != nil {
		t.Fatal(err)
	}
	if err := c.SetConfig(ctx, "usage", "config.usage.x", []any{2, 4}); err != nil {
		t.Fatal(err)
	}
	want := []string{`settings config.plugins.demo.n=8 hdr=1`, `settings config.usage.x=[2,4] hdr=1`}
	if !reflect.DeepEqual(*calls, want) {
		t.Fatalf("calls: %q", *calls)
	}
	var rej *RejectedError
	if err := c.SetConfig(ctx, "usage", "config.usage.x", "bad"); !errors.As(err, &rej) {
		t.Errorf("the plugin's refusal is a rejection: %v", err)
	}
	if err := c.SetConfig(ctx, "bad key!", "config.x", 1); err == nil {
		t.Error("a section key outside the allowed characters is refused")
	}
}

func TestDreambox_SetConfigNeedsTheSwitch(t *testing.T) {
	ctx := context.Background()
	c, calls := dreamboxSetter(t, false)
	if c.CanWriteSettings(ctx) {
		t.Error("the switch is off: read-only")
	}
	if err := c.SetConfig(ctx, "usage", "config.usage.x", 1); !errors.Is(err, ErrSettingsWritesOff) {
		t.Errorf("want ErrSettingsWritesOff, got %v", err)
	}
	if len(*calls) != 0 {
		t.Errorf("nothing may be sent while the switch is off: %q", *calls)
	}
}
