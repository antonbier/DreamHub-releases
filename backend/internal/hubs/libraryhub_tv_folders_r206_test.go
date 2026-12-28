package hubs

import (
	"context"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// R2-06: a row offers trash only to someone whose right the route needs, and only for a file the planner moves.
func TestTVFoldersTrashOnlyWhereTheProfileAndThePlannerAllow(t *testing.T) {
	f := newFolderFixture(t)
	f.fb.mem = recfs.NewMem(map[string]string{
		fixRoot + "/Lower.ts": "x",
		fixRoot + "/Clip.TS":  "x",
		fixRoot + "/V.mp4":    "x",
	})
	loc := tvFolderRootID(fixRoot)
	actions := func(user store.User) map[string]string {
		code, p, body := f.callAs(user, "loc="+loc)
		if code != 200 {
			t.Fatalf("%d %s", code, body)
		}
		out := map[string]string{}
		for _, it := range p.Items {
			out[it.K[strings.LastIndex(it.K, "/")+1:]] = strings.Join(it.A, ",")
		}
		return out
	}
	ctx := box.With(context.Background(), "main")
	admin, _ := f.e.st.EnsureDefaultUser(ctx)
	viewer := store.User{ID: 99, Role: store.RoleUser}
	if a := actions(admin); a["Lower.ts"] != "play,seen,trash" || a["Clip.TS"] != "play,seen" || a["V.mp4"] != "play,seen" {
		t.Errorf("admin: %v", a)
	}
	if a := actions(viewer); a["Lower.ts"] != "play,seen" || a["Clip.TS"] != "play,seen" || a["V.mp4"] != "play,seen" {
		t.Errorf("viewer without recordings.manage: %v", a)
	}
}
