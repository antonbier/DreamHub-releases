package webcontrol

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestEditorRestore_Path confirms the fix for a real-box bug found reading
// WebBouquetEditor's own source (BouquetEditor.py, confirmed live
// 2026-10-09): backup takes a bare name it sanitizes, joins with "/tmp" and
// appends ".tar" to itself, but restore takes that result as a literal
// path and only checks exists() on it — so restore must be given the same
// name backup was, reconstructed into the path backup actually wrote.
func TestEditorRestore_Path(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.FormValue("Filename")
		w.Write([]byte(`<e2simplexmlresult><e2state>True</e2state><e2statetext>ok</e2statetext></e2simplexmlresult>`))
	}))
	defer srv.Close()

	c := NewHTTPClient(srv.URL)
	c.AllowWrites = true
	if err := c.EditorRestore(context.Background(), "dreamhub-20261009-195423-ab12"); err != nil {
		t.Fatal(err)
	}
	if want := "/tmp/dreamhub_20261009_195423_ab12.tar"; got != want {
		t.Errorf("Filename = %q, want %q", got, want)
	}
}

// togglelock goes to the plugin with the reference and the PIN as its own
// form fields (sRef, password), and a refusal comes back as a RejectedError.
func TestToggleLock_Request(t *testing.T) {
	var path, ref, pin string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, ref, pin = r.URL.Path, r.FormValue("sRef"), r.FormValue("password")
		state := "True"
		if pin != "1234" {
			state = "False"
		}
		w.Write([]byte(`<e2simplexmlresult><e2state>` + state + `</e2state><e2statetext>x</e2statetext></e2simplexmlresult>`))
	}))
	defer srv.Close()
	c := NewHTTPClient(srv.URL)
	c.AllowWrites = true
	if err := c.ToggleLock(context.Background(), "1:0:19:283D:3FB:1:C00000:0:0:0:", "1234"); err != nil {
		t.Fatal(err)
	}
	if path != "/bouqueteditor/web/togglelock" || ref != "1:0:19:283D:3FB:1:C00000:0:0:0:" || pin != "1234" {
		t.Errorf("sent %s %q %q", path, ref, pin)
	}
	var rej *RejectedError
	if err := c.ToggleLock(context.Background(), "x", "0000"); !errors.As(err, &rej) {
		t.Errorf("a refusal must be a RejectedError, got %v", err)
	}
	c.AllowWrites = false
	if err := c.ToggleLock(context.Background(), "x", "1234"); !errors.Is(err, ErrWritesDisabled) {
		t.Errorf("writes off: %v", err)
	}
}
