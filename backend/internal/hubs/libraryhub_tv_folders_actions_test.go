package hubs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// B-2: a row of the folder view plays, is marked and is trashed by its exact file, also when the index does not know it.

func (f *folderBoxes) FolderFile(_ context.Context, p string) (string, string, folderState) {
	for _, root := range f.roots {
		if f.offline[root] && strings.HasPrefix(p, root+"/") {
			return "", "", folderOffline
		}
	}
	clean, kind, err := recfs.ResolveFile(f.mem, p, f.roots)
	switch {
	case err == nil:
		return clean, kind, folderOK
	case strings.Contains(err.Error(), "outside"):
		return "", "", folderBad
	}
	return "", "", folderGone
}

func (f *folderBoxes) PlanTrashPaths(_ context.Context, _ store.User, paths []string) (plan.Plan, error) {
	f.asked = append(f.asked, paths...)
	return plan.Plan{ID: "tokF"}, nil
}

func (f *fixture) post(t *testing.T, h http.HandlerFunc, body string) (int, string) {
	t.Helper()
	ctx := box.With(context.Background(), "main")
	user, _ := f.e.st.EnsureDefaultUser(ctx)
	r := httptest.NewRequest("POST", "/x", strings.NewReader(body)).WithContext(httpx.WithUser(ctx, user))
	w := httptest.NewRecorder()
	h(w, r)
	return w.Code, w.Body.String()
}

func (f *fixture) rowOf(t *testing.T, name string) tvFolderItem {
	t.Helper()
	files, _, _ := f.walk(t, f.locID(t, fixRoot), "", "az", 60)
	for _, it := range files {
		if strings.HasSuffix(it.K, "/"+name) {
			return it
		}
	}
	t.Fatalf("%s not listed", name)
	return tvFolderItem{}
}

func TestTVFoldersRowsSayWhichActionsTheyHave(t *testing.T) {
	f := newFolderFixture(t)
	f.fb.asked = nil
	if got := f.rowOf(t, "Neu.ts").A; strings.Join(got, ",") != "play,seen,trash" {
		t.Errorf("a recording the index does not know: %v", got)
	}
	if got := f.rowOf(t, "Sendung 03.ts").A; strings.Join(got, ",") != "play,seen,trash" {
		t.Errorf("an indexed recording: %v", got)
	}
	if got := f.rowOf(t, "Unbekannt.mp4").A; strings.Join(got, ",") != "play,seen" {
		t.Errorf("a plain video plays and is marked, the trash has no plan for it yet: %v", got)
	}
}

func TestTVFoldersPlayAFileTheIndexDoesNotKnow(t *testing.T) {
	f := newFolderFixture(t)
	pb := &playBox{}
	f.e.hub.WC = pb
	neu, vid := f.rowOf(t, "Neu.ts"), f.rowOf(t, "Unbekannt.mp4")
	if code, body := f.post(t, f.e.hub.tvPlay, `{"key":`+strconv.Quote(neu.K)+`}`); code != 200 {
		t.Fatalf("play: %d %s", code, body)
	}
	if code, body := f.post(t, f.e.hub.tvPlay, `{"key":`+strconv.Quote(vid.K)+`,"start":0}`); code != 200 {
		t.Fatalf("play video: %d %s", code, body)
	}
	if len(pb.played) != 2 || pb.played[0] != "1:0:0:0:0:0:0:0:0:0:"+fixRoot+"/Neu.ts" || pb.played[1] != "4097:0:0:0:0:0:0:0:0:0:"+fixRoot+"/Unbekannt.mp4" {
		t.Fatalf("the player got %v", pb.played)
	}
}

func TestTVFoldersExactFileIsCheckedAtUseTime(t *testing.T) {
	f := newFolderFixture(t)
	pb := &playBox{}
	f.e.hub.WC = pb
	neu := f.rowOf(t, "Neu.ts")
	pre := neu.K[:strings.Index(neu.K, "#")+1]
	// the file goes away between the listing and the press
	f.fb.mem.Remove(fixRoot + "/Neu.ts")
	if code, _ := f.post(t, f.e.hub.tvPlay, `{"key":`+strconv.Quote(neu.K)+`}`); code != 404 {
		t.Errorf("a vanished file: %d", code)
	}
	for _, p := range []string{
		"/etc/passwd", "/media/hdd/movie/../../etc/x.ts", fixRoot + "/.versteckt.ts", fixRoot + "/nur-sidecar.ts.meta",
		"/media/hdd/other/x.ts", fixRoot, "relative.ts", "",
	} {
		key := strings.Replace(pre, "#", "#"+p, 1)
		for name, h := range map[string]http.HandlerFunc{"play": f.e.hub.tvPlay, "seen": f.e.hub.tvSeen, "trash": f.e.hub.tvTrashPlan} {
			body := `{"key":` + strconv.Quote(key) + `,"seen":true}`
			if code, out := f.post(t, h, body); code == 200 {
				t.Errorf("%s of %q allowed: %s", name, p, out)
			}
		}
	}
	// another box's key
	other := strings.Replace(pre, "box-main", "box-other", 1) + fixRoot + "/Unbekannt.mp4"
	if code, _ := f.post(t, f.e.hub.tvSeen, `{"key":`+strconv.Quote(other)+`,"seen":true}`); code == 200 {
		t.Error("another box's key allowed")
	}
	if len(pb.played) != 0 {
		t.Errorf("nothing may play: %v", pb.played)
	}
	if len(f.fb.asked) != 0 {
		t.Errorf("nothing may be planned: %v", f.fb.asked)
	}
}

func TestTVFoldersSeenAndTrashPlanOfAnUnknownFile(t *testing.T) {
	f := newFolderFixture(t)
	neu := f.rowOf(t, "Neu.ts")
	if code, out := f.post(t, f.e.hub.tvSeen, `{"key":`+strconv.Quote(neu.K)+`,"seen":true}`); code != 200 {
		t.Fatalf("seen: %d %s", code, out)
	}
	if got := f.rowOf(t, "Neu.ts"); got.W != 2 {
		t.Errorf("the mark shows in the folder: %+v", got)
	}
	if code, out := f.post(t, f.e.hub.tvSeen, `{"key":`+strconv.Quote(neu.K)+`,"seen":false}`); code != 200 {
		t.Fatalf("unseen: %d %s", code, out)
	}
	if got := f.rowOf(t, "Neu.ts"); got.W != 0 {
		t.Errorf("unseen: %+v", got)
	}
	code, out := f.post(t, f.e.hub.tvTrashPlan, `{"key":`+strconv.Quote(neu.K)+`}`)
	if code != 200 {
		t.Fatalf("trash plan: %d %s", code, out)
	}
	var pl struct {
		Token string   `json:"token"`
		Lines []string `json:"lines"`
	}
	_ = json.Unmarshal([]byte(out), &pl)
	if pl.Token != "tokF" || len(f.fb.asked) != 1 || f.fb.asked[0] != fixRoot+"/Neu.ts" || len(pl.Lines) != 2 || pl.Lines[1] != "Neu" {
		t.Errorf("plan %+v asked %v", pl, f.fb.asked)
	}
	// a plain video: the seen mark works, no trash plan is offered by the media hub
	vid := f.rowOf(t, "Unbekannt.mp4")
	if code, out := f.post(t, f.e.hub.tvSeen, `{"key":`+strconv.Quote(vid.K)+`,"seen":true}`); code != 200 {
		t.Fatalf("video seen: %d %s", code, out)
	}
}
