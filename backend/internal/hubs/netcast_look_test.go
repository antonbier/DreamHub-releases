package hubs

import (
	"os"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/iptv"
	logomock "github.com/antonbier/DreamHub/backend/internal/logosearch/mock"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

func reviewEnv(t *testing.T) (*matchEnv, string, string) {
	t.Helper()
	e := newMatchEnv(t)
	e.h.Channels.Plans = plan.NewService(e.h.Channels.Store, nil)
	e.h.Channels.Logos = logomock.Source{}
	dir := t.TempDir()
	SetLogoDir(dir)
	t.Cleanup(func() { SetLogoDir("") })
	return e, dir, e.idOf(t, "netcast:bigtv", "Alpen Journal")
}

func item(id string) string { return `{"provider":"netcast:bigtv","channel":` + jsonQ(id) + `}` }

// Looking at channels reports what is there and saves nothing.
func TestReviewLooksAndChangesNothing(t *testing.T) {
	e, dir, id := reviewEnv(t)
	code, out := e.post(t, e.h.review, `{"items":[`+item(id)+`,{"provider":"netcast:bigtv","channel":"gone"}]}`, e.admin)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	list, _ := out["channels"].([]any)
	if len(list) != 1 || out["missing"].(float64) != 1 {
		t.Fatalf("channels / missing: %v", out)
	}
	c := list[0].(map[string]any)
	if c["name"] != "Alpen Journal" || c["guide"] == nil || c["twin"] == nil || c["picon"] == nil {
		t.Fatalf("a channel's findings: %v", c)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("looking wrote %d files", len(left))
	}
	if tw, _ := e.h.Channels.Store.IPTVTwins(e.ctx); len(tw) != 0 {
		t.Errorf("looking remembered a twin: %v", tw)
	}
	if code, _ := e.post(t, e.h.review, `{"items":[]}`, e.admin); code != 400 {
		t.Errorf("an empty look: %d", code)
	}
}

// A picon offered for a channel without one; once taken, the channel has it.
func TestReviewPlanTwinsAndPiconsOnlyAfterConfirm(t *testing.T) {
	e, dir, id := reviewEnv(t)
	body := `{"twins":[{"provider":"netcast:bigtv","channel":` + jsonQ(id) + `,"service":` + jsonQ(mock.TVZDF.ServiceReference) + `}],` +
		`"picons":[{"provider":"netcast:bigtv","channel":` + jsonQ(id) + `,"path":"countries/austria/atv-at.png"}]}`
	code, out := e.post(t, e.h.planReview, body, e.admin)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	changes := out["plan"].(map[string]any)["changes"].([]any)
	if len(changes) != 2 {
		t.Fatalf("changes: %v", changes)
	}
	// The preview saved nothing.
	if tw, _ := e.h.Channels.Store.IPTVTwins(e.ctx); len(tw) != 0 {
		t.Errorf("the preview remembered a twin: %v", tw)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("the preview wrote a picon")
	}
	e.apply(t, out)
	en, _ := e.h.entryOf(e.ctx, "netcast:bigtv", id)
	tw, _ := e.h.Channels.Store.IPTVTwins(e.ctx)
	if got := tw[iptvIdentHex(iptvKey(en))]; got.ServiceRef != mock.TVZDF.ServiceReference {
		t.Errorf("twin: %v", tw)
	}
	if !hasLogoOverride(iptv.EntryRef(en)) {
		t.Error("the picon is not in place")
	}
	// The next look knows both.
	_, out = e.post(t, e.h.review, `{"items":[`+item(id)+`]}`, e.admin)
	c := out["channels"].([]any)[0].(map[string]any)
	if c["picon"].(map[string]any)["has"] != true || c["twin"].(map[string]any)["current"] == nil || c["guide"].(map[string]any)["state"] != "twin" && c["guide"].(map[string]any)["state"] != "ok" {
		t.Errorf("after: %v", c)
	}
	// The same picks again change nothing.
	if code, _ = e.post(t, e.h.planReview, `{"twins":[{"provider":"netcast:bigtv","channel":`+jsonQ(id)+`,"service":`+jsonQ(mock.TVZDF.ServiceReference)+`}]}`, e.admin); code != 409 {
		t.Errorf("a twin already remembered: %d", code)
	}
}

func TestReviewPlanRefusesWhatDoesNotFit(t *testing.T) {
	e, _, id := reviewEnv(t)
	for name, body := range map[string]string{
		"nothing":        `{}`,
		"unknown box":    `{"twins":[{"provider":"netcast:bigtv","channel":` + jsonQ(id) + `,"service":"1:0:1:dead:beef:1:c00000:0:0:0:"}]}`,
		"unknown source": `{"twins":[{"provider":"netcast:bigtv","channel":"zzz","service":` + jsonQ(mock.TVZDF.ServiceReference) + `}]}`,
		"bad path":       `{"picons":[{"provider":"netcast:bigtv","channel":` + jsonQ(id) + `,"path":"../../etc/passwd"}]}`,
		"gone channel":   `{"picons":[{"provider":"netcast:bigtv","channel":"zzz","path":"countries/austria/atv-at.png"}]}`,
	} {
		if code, out := e.post(t, e.h.planReview, body, e.admin); code < 400 {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	over := make([]string, reviewMaxChanges+1)
	for i := range over {
		over[i] = `{"provider":"netcast:bigtv","channel":` + jsonQ(id) + `,"service":` + jsonQ(mock.TVZDF.ServiceReference) + `}`
	}
	if code, _ := e.post(t, e.h.planReview, `{"twins":[`+strings.Join(over, ",")+`]}`, e.admin); code != 400 {
		t.Errorf("too many: %d", code)
	}
}

// The plan capability builds the same plan as the route and stays a plan.
func TestReviewCapabilityIsAPlanCapability(t *testing.T) {
	e, _, _ := reviewEnv(t)
	ent := e.h.reviewPlanCapability()
	if ent.Kind != capability.Plan || ent.ID != "iptv.channels.review" {
		t.Fatalf("%+v", ent)
	}
}
