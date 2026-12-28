package hubs

import (
	"net/url"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// W12: a timer hit names its timer, by the identity the page keys its rows by.
func TestTimerPathNamesTheTimer(t *testing.T) {
	got := timerPath(webcontrol.Timer{ServiceReference: "1:0:19:283D:3FB:1:C00000:0:0:0:", Begin: 1000, End: 4000})
	u, err := url.Parse(got)
	if err != nil || u.Path != "/timers" {
		t.Fatalf("%q: %v", got, err)
	}
	if v := u.Query().Get("timer"); v != "1:0:19:283D:3FB:1:C00000:0:0:0:|1000|4000" {
		t.Errorf("timer = %q", v)
	}
}
