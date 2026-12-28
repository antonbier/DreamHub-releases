package hubs

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// IR: an Xtream stream address holds the login in its path, which the
// address-based check does not see; the list must still mark those channels.
func TestXtreamChannelsAreMarkedWithLogin(t *testing.T) {
	e, host, _ := xtreamEnv(t)
	v := e.addXtream(t, host)
	rec := e.call(e.admin, e.h.read, "POST", "/x", fmt.Sprintf(`{"id":"p:%d"}`, v.ID), "")
	var list struct{ Channels []IPTVChannel }
	json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Channels) != 2 {
		t.Fatalf("channels: %s", rec.Body)
	}
	for _, c := range list.Channels {
		if !c.HasLogin {
			t.Errorf("%s is not marked with a login", c.Name)
		}
	}
}

// IR: the adult permission is read at every use, not only when the list was
// opened: an admin who takes it away from a profile closes the open list too.
func TestAdultPermissionIsRecheckedOnAKeptList(t *testing.T) {
	e := newLibraryEnv(t)
	allowed := e.viewer
	allowed.Overrides = map[string]bool{"iptv.adult": true}
	token, chs, _ := e.open(t, allowed)
	if len(chs) != 4 {
		t.Fatalf("allowed: %+v", chs)
	}
	body := `{"token":"` + token + `","id":1}`
	// still allowed: the channel is known (play fails later at the box or not at all, but not as a refused number)
	if rec := e.call(allowed, e.h.logo, "GET", "/l?token="+token+"&id=1", "", ""); rec.Code == http.StatusBadRequest {
		t.Fatalf("allowed profile refused: %d", rec.Code)
	}
	// the same profile, permission taken away, same token
	revoked := e.viewer
	for _, route := range []struct {
		name string
		rec  func() int
		want int
	}{
		{"play", func() int { return e.call(revoked, e.h.play, "POST", "/p", body, "").Code }, http.StatusBadRequest},
		{"logo", func() int { return e.call(revoked, e.h.logo, "GET", "/l?token="+token+"&id=1", "", "").Code }, http.StatusNotFound},
		{"guide channel", func() int { return e.call(revoked, e.h.guideChannel, "POST", "/g", body, "").Code }, http.StatusBadRequest},
	} {
		if got := route.rec(); got != route.want {
			t.Errorf("%s after the permission was taken away: %d, want %d", route.name, got, route.want)
		}
	}
	if !strings.Contains(adultTestList, "After Dark") {
		t.Fatal("fixture changed")
	}
}
