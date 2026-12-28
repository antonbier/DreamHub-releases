package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	atmock "github.com/antonbier/DreamHub/backend/internal/autotimer/mock"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

const bauerTS = mock.Root + "20260608 2048 - RTL Television - Inselherz International.ts"

type folderResp struct {
	Dir        string `json:"dir"`
	Parent     string `json:"parent"`
	Subfolders []struct {
		Path string `json:"path"`
		Name string `json:"name"`
	} `json:"subfolders"`
	Movies []struct {
		Title       string `json:"title"`
		Filename    string `json:"filename"`
		IsRecording bool   `json:"isRecording"`
		InUse       string `json:"inUse"`
		Time        int64  `json:"time"`
	} `json:"movies"`
	FileOps struct {
		Available bool   `json:"available"`
		Reason    string `json:"reason"`
	} `json:"fileOps"`
}

func (e *env) folder(t *testing.T, dir string) folderResp {
	t.Helper()
	p := "/api/v1/media/movies"
	if dir != "" {
		p += "?dir=" + strings.ReplaceAll(dir, " ", "%20")
	}
	resp, b := e.do(t, "GET", p, "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list %q: %d %s", dir, resp.StatusCode, b)
	}
	var f folderResp
	json.Unmarshal(b, &f)
	return f
}

func (e *env) apply(t *testing.T, id string) (*http.Response, []byte) {
	t.Helper()
	return e.do(t, "POST", "/api/v1/plans/"+id+"/apply", "", nil)
}

func (e *env) plan(t *testing.T, path, body string) (planResp, int, []byte) {
	t.Helper()
	resp, b := e.do(t, "POST", path, body, nil)
	var p planResp
	json.Unmarshal(b, &p)
	return p, resp.StatusCode, b
}

func TestMedia_BrowsesFolders(t *testing.T) {
	e := newEnv(t)
	root := e.folder(t, "")
	if root.Dir != mock.Root || root.Parent != "" || !root.FileOps.Available {
		t.Fatalf("unexpected root listing: %+v", root)
	}
	if len(root.Subfolders) != 1 || root.Subfolders[0].Name != "Tatort" {
		t.Fatalf("expected the Tatort subfolder, got %+v", root.Subfolders)
	}
	var titles []string
	for _, m := range root.Movies {
		titles = append(titles, m.Title)
	}
	// The trashed recording is not listed; the .mkv is, as a non-recording.
	if len(root.Movies) != 2 || !strings.Contains(strings.Join(titles, "|"), "Inselherz International") {
		t.Fatalf("unexpected root movies: %v", titles)
	}

	sub := e.folder(t, root.Subfolders[0].Path)
	if sub.Parent != mock.Root || len(sub.Movies) != 1 || sub.Movies[0].Title != "Tatort: Borowski und das Haus am Meer" {
		t.Fatalf("unexpected subfolder listing: %+v", sub)
	}

	resp, b := e.do(t, "GET", "/api/v1/media/movies?dir=/etc", "", nil)
	if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusBadRequest || code != "outside_folders" {
		t.Errorf("listing outside the recording folders must be refused, got %d %s", resp.StatusCode, b)
	}
}

func TestMedia_RenamePreviewThenApply(t *testing.T) {
	e := newEnv(t)
	p, status, b := e.plan(t, "/api/v1/media/rename/plan", fmt.Sprintf(`{"path":%q,"newName":"Inselherz International - Folge 7"}`, "/"+bauerTS))
	if status != http.StatusOK || p.Plan.Action != "media.rename" {
		t.Fatalf("plan: %d %s", status, b)
	}
	if len(p.Plan.Changes) != 7 {
		t.Fatalf("the preview must list every file of the recording (7), got %d: %s", len(p.Plan.Changes), b)
	}
	if e.folder(t, "").Movies[0].Title == "" || !strings.Contains(fmt.Sprint(e.folder(t, "").Movies), "20260608 2048") {
		t.Fatal("a preview must not change anything")
	}
	if resp, b := e.apply(t, p.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	listing := fmt.Sprint(e.folder(t, "").Movies)
	if !strings.Contains(listing, "Folge 7.ts") || strings.Contains(listing, "20260608 2048") {
		t.Errorf("the listing must show the new name: %s", listing)
	}
	_, b = e.do(t, "GET", "/api/v1/changes?limit=1", "", nil)
	if !strings.Contains(string(b), "media.rename") {
		t.Errorf("the rename must be in the change log: %s", b)
	}
}

func TestMedia_InUseIsRefused(t *testing.T) {
	// Played on the box right now.
	box := mock.New()
	box.Playing = "1:0:0:0:0:0:0:0:0:0:" + bauerTS
	e := newEnvWith(t, box)
	_, status, b := e.plan(t, "/api/v1/media/rename/plan", fmt.Sprintf(`{"path":%q,"newName":"X"}`, bauerTS))
	if code, _, _ := errCode(t, b); status != http.StatusConflict || code != "media_in_use" || !strings.Contains(string(b), `"playing"`) {
		t.Fatalf("renaming a recording being played must be refused, got %d %s", status, b)
	}

	// Being written by a running timer.
	writing := mock.New()
	e = newEnvWithOptions(t, recordingInto{writing, bauerTS}, atmock.New(), writing.FS)
	_, status, b = e.plan(t, "/api/v1/media/trash/plan", fmt.Sprintf(`{"paths":[%q]}`, bauerTS))
	if code, _, _ := errCode(t, b); status != http.StatusConflict || code != "media_in_use" || !strings.Contains(string(b), `"recording"`) {
		t.Fatalf("trashing a recording being written must be refused, got %d %s", status, b)
	}
}

func TestMedia_ListMarksInUse(t *testing.T) {
	inUse := func(e *env) map[string]string {
		out := map[string]string{}
		for _, m := range e.folder(t, "").Movies {
			out[strings.TrimPrefix(m.Filename, "/")] = m.InUse
		}
		return out
	}

	box := mock.New()
	box.Playing = "1:0:0:0:0:0:0:0:0:0:" + bauerTS
	got := inUse(newEnvWith(t, box))
	if got[bauerTS] != "playing" {
		t.Errorf("a recording played on the box must be marked playing, got %q", got[bauerTS])
	}
	for f, why := range got {
		if f != bauerTS && why != "" {
			t.Errorf("only the played recording may be marked, %s is %q", f, why)
		}
	}

	writing := mock.New()
	got = inUse(newEnvWithOptions(t, recordingInto{writing, bauerTS}, atmock.New(), writing.FS))
	if got[bauerTS] != "recording" {
		t.Errorf("a recording being written must be marked recording, got %q", got[bauerTS])
	}
}

// The list is newest first, whatever order the box answers in.
func TestMedia_ListIsNewestFirst(t *testing.T) {
	e := newEnv(t)
	movies := e.folder(t, "").Movies
	if len(movies) < 2 {
		t.Skip("the mock has fewer than two recordings in its first folder")
	}
	for i := 1; i < len(movies); i++ {
		if movies[i].Time > movies[i-1].Time {
			t.Errorf("recording %d (%d) is newer than the one before it (%d)", i, movies[i].Time, movies[i-1].Time)
		}
	}
}

// recordingInto reports a running timer writing into file.
type recordingInto struct {
	*mock.Client
	file string
}

func (b recordingInto) TimerList(ctx context.Context) ([]webcontrol.Timer, error) {
	timers, err := b.Client.TimerList(ctx)
	return append(timers, webcontrol.Timer{Name: "running", State: webcontrol.TimerRunning, Filename: b.file}), err
}

func TestMedia_InUseAtApplyTimeIsRefused(t *testing.T) {
	box := mock.New()
	e := newEnvWith(t, box)
	p, status, b := e.plan(t, "/api/v1/media/rename/plan", fmt.Sprintf(`{"path":%q,"newName":"X"}`, bauerTS))
	if status != http.StatusOK {
		t.Fatalf("plan: %d %s", status, b)
	}
	box.Playing = "1:0:0:0:0:0:0:0:0:0:" + bauerTS // started playing after the preview
	resp, b := e.apply(t, p.Plan.ID)
	if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "media_in_use" {
		t.Fatalf("expected 409 media_in_use at apply, got %d %s", resp.StatusCode, b)
	}
	if !strings.Contains(fmt.Sprint(e.folder(t, "").Movies), "20260608 2048") {
		t.Error("nothing may have been renamed")
	}
}

func TestMedia_StaleRenameIsRejected(t *testing.T) {
	e := newEnv(t)
	a, _, _ := e.plan(t, "/api/v1/media/rename/plan", fmt.Sprintf(`{"path":%q,"newName":"A"}`, bauerTS))
	b, _, _ := e.plan(t, "/api/v1/media/rename/plan", fmt.Sprintf(`{"path":%q,"newName":"B"}`, bauerTS))
	if resp, body := e.apply(t, b.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply B: %d %s", resp.StatusCode, body)
	}
	resp, body := e.apply(t, a.Plan.ID)
	if code, _, _ := errCode(t, body); resp.StatusCode != http.StatusConflict || code != "plan_stale" {
		t.Fatalf("plan A no longer describes the files: expected plan_stale, got %d %s", resp.StatusCode, body)
	}
}

func TestMedia_TrashRestoreEmpty(t *testing.T) {
	box := mock.New()
	e := newEnvWith(t, box)
	p, status, b := e.plan(t, "/api/v1/media/trash/plan", fmt.Sprintf(`{"paths":[%q]}`, bauerTS))
	if status != http.StatusOK || p.Plan.Action != "media.trash" {
		t.Fatalf("trash plan: %d %s", status, b)
	}
	if resp, b := e.apply(t, p.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	if len(e.folder(t, "").Movies) != 1 {
		t.Fatal("a trashed recording must disappear from the listing")
	}

	_, b = e.do(t, "GET", "/api/v1/media/trash", "", nil)
	var trash struct {
		Items []struct {
			Path, Title string
			Size        int64
		} `json:"items"`
	}
	json.Unmarshal(b, &trash)
	if len(trash.Items) != 2 {
		t.Fatalf("expected the new and the fixture's trashed recording, got %s", b)
	}

	restore, status, b := e.plan(t, "/api/v1/media/trash/restore/plan", fmt.Sprintf(`{"paths":[%q]}`, bauerTS+".trash"))
	if status != http.StatusOK {
		t.Fatalf("restore plan: %d %s", status, b)
	}
	e.apply(t, restore.Plan.ID)
	if len(e.folder(t, "").Movies) != 2 {
		t.Fatal("the restored recording must be listed again")
	}

	old := mock.Root + "20250101 2015 - ZDF - Alte Doku.ts.trash"
	empty, status, b := e.plan(t, "/api/v1/media/trash/empty/plan", fmt.Sprintf(`{"paths":[%q]}`, old))
	if status != http.StatusOK || len(empty.Plan.Changes) != 2 {
		t.Fatalf("empty plan must list the trashed file and its .ts.meta: %d %s", status, b)
	}
	before := len(box.FS.Paths())
	if resp, b := e.apply(t, empty.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply empty: %d %s", resp.StatusCode, b)
	}
	if len(box.FS.Paths()) != before-2 {
		t.Errorf("emptying must delete exactly the listed files")
	}
}

// A recording with the trashed one's name exists again: the trash entry can't be
// emptied, because that would delete the new recording too (review finding, 2026-12-06).
func TestMedia_EmptyTrashRefusesWhenARecordingWithTheNameExistsAgain(t *testing.T) {
	box := mock.New()
	e := newEnvWith(t, box)
	p, status, b := e.plan(t, "/api/v1/media/trash/plan", fmt.Sprintf(`{"paths":[%q]}`, bauerTS))
	if status != http.StatusOK {
		t.Fatalf("trash plan: %d %s", status, b)
	}
	if resp, b := e.apply(t, p.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	// The first entry in the batch can be emptied on its own. The second
	// gained a live twin, so the entire preview must be refused.
	other := mock.Root + "Tatort/Another.ts.trash"
	box.FS.Put(other, "another trashed recording")
	for _, f := range []string{bauerTS, bauerTS + ".meta", bauerTS + ".cuts"} {
		box.FS.Put(f, "new recording")
	}
	before := box.FS.Paths()
	_, status, b = e.plan(t, "/api/v1/media/trash/empty/plan", fmt.Sprintf(`{"paths":[%q,%q]}`, other, bauerTS+".trash"))
	if code, _, _ := errCode(t, b); status != http.StatusConflict || code != "live_recording_exists" {
		t.Fatalf("expected 409 live_recording_exists, got %d %s", status, b)
	}
	if !slices.Equal(box.FS.Paths(), before) || content(box, other) != "another trashed recording" || content(box, bauerTS) != "new recording" {
		t.Fatal("refusing the batch changed a recording")
	}
}

func TestMedia_OffTheBoxFileOpsAreUnavailableNotBroken(t *testing.T) {
	e := newEnvWithOptions(t, mock.New(), atmock.New(), nil)
	f := e.folder(t, "")
	if f.FileOps.Available || f.FileOps.Reason != "notOnBox" || len(f.Movies) == 0 {
		t.Fatalf("browsing works, file operations say why they're off: %+v", f)
	}
	_, status, b := e.plan(t, "/api/v1/media/trash/plan", fmt.Sprintf(`{"paths":[%q]}`, bauerTS))
	if code, _, _ := errCode(t, b); status != http.StatusConflict || code != "file_ops_unavailable" {
		t.Fatalf("expected 409 file_ops_unavailable, got %d %s", status, b)
	}
}

func TestMedia_ReadOnlyRunPreviewsButNeverTouchesFiles(t *testing.T) {
	box := mock.New()
	e := newEnvWithReadOnlyFiles(t, box)
	before := box.FS.Paths()
	p, status, b := e.plan(t, "/api/v1/media/trash/plan", fmt.Sprintf(`{"paths":[%q]}`, bauerTS))
	if status != http.StatusOK {
		t.Fatalf("previews still work read-only: %d %s", status, b)
	}
	resp, b := e.apply(t, p.Plan.ID)
	if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "writes_disabled" {
		t.Fatalf("expected 409 writes_disabled, got %d %s", resp.StatusCode, b)
	}
	if after := box.FS.Paths(); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Error("a read-only run must not change any file")
	}
}

type suggestResp struct {
	Suggestions []struct {
		Name   string `json:"name"`
		Source string `json:"source"`
		Kind   string `json:"kind"`
	} `json:"suggestions"`
}

func (e *env) suggest(t *testing.T, path, source string) (int, suggestResp, []byte) {
	t.Helper()
	resp, b := e.do(t, "POST", "/api/v1/media/rename/suggest", fmt.Sprintf(`{"path":%q,"source":%q}`, path, source), nil)
	var s suggestResp
	json.Unmarshal(b, &s)
	return resp.StatusCode, s, b
}

const tatortTS = mock.Root + "Tatort/20260920 2015 - Das Erste HD - Tatort_ Borowski und das Haus am Meer.ts"

func TestMedia_NameSuggestions(t *testing.T) {
	e := newEnv(t)

	// Metadata: always available, built from .ts.meta; colons made SMB-safe.
	status, s, b := e.suggest(t, tatortTS, "metadata")
	if status != http.StatusOK || len(s.Suggestions) != 1 || s.Suggestions[0].Name != "Tatort - Borowski und das Haus am Meer" {
		t.Fatalf("metadata suggestion: %d %s", status, b)
	}

	// TMDB and AI need their keys first — a clear code, not a failure.
	for source, code := range map[string]string{"tmdb": "tmdb_not_configured", "ai": "ai_not_configured"} {
		status, _, b := e.suggest(t, tatortTS, source)
		if got, _, _ := errCode(t, b); status != http.StatusConflict || got != code {
			t.Errorf("%s without a key: want 409 %s, got %d %s", source, code, status, b)
		}
	}
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"tmdb.apiKey":"k","ai.openai.apiKey":"sk-test"}}`, nil)

	status, s, b = e.suggest(t, tatortTS, "tmdb")
	if status != http.StatusOK || len(s.Suggestions) != 2 || s.Suggestions[1].Name != "Tatort - Borowski und das Haus am Meer (2026)" || s.Suggestions[1].Kind != "movie" {
		t.Fatalf("tmdb suggestions: %d %s", status, b)
	}

	status, s, b = e.suggest(t, tatortTS, "ai")
	if status != http.StatusOK || len(s.Suggestions) != 1 || s.Suggestions[0].Source != "ai" {
		t.Fatalf("ai suggestion: %d %s", status, b)
	}
	// The daily token budget is used up (the mock provider spends none, so
	// the limit is lowered to zero here).
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"ai.dailyTokens":0}}`, nil)
	status, _, b = e.suggest(t, tatortTS, "ai")
	if got, _, _ := errCode(t, b); status != http.StatusTooManyRequests || got != "ai_budget_exceeded" {
		t.Fatalf("expected ai_budget_exceeded, got %d %s", status, b)
	}

	// A suggestion changes nothing on its own.
	if !strings.Contains(fmt.Sprint(e.folder(t, mock.Root+"Tatort/").Movies), "Tatort_ Borowski") {
		t.Error("suggesting must not rename anything")
	}
}

func TestMedia_RenameCanAlsoChangeTheTitle(t *testing.T) {
	box := mock.New()
	e := newEnvWith(t, box)

	// File name and title together: every file, plus the title change.
	p, status, b := e.plan(t, "/api/v1/media/rename/plan", fmt.Sprintf(`{"path":%q,"newName":"Inselherz - Folge 7","title":"Inselherz International – Folge 7"}`, "/"+bauerTS))
	if status != http.StatusOK || len(p.Plan.Changes) != 8 || !strings.Contains(string(b), `"meta.title"`) {
		t.Fatalf("plan: %d %s", status, b)
	}
	if resp, b := e.apply(t, p.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	newTS := mock.Root + "Inselherz - Folge 7.ts"
	meta, err := box.FS.ReadFile(newTS + ".meta")
	lines := strings.Split(string(meta), "\n")
	if err != nil || len(lines) < 4 || lines[1] != "Inselherz International – Folge 7" || lines[0] != "1:0:19:2EE3:441:1:C00000:0:0:0:" || lines[3] != "1780944521" {
		t.Fatalf("only line 2 may change: %q %v", meta, err)
	}

	// The title alone, file name unchanged.
	p, status, b = e.plan(t, "/api/v1/media/rename/plan", fmt.Sprintf(`{"path":%q,"newName":"Inselherz - Folge 7","title":"Nur der Titel"}`, newTS))
	if status != http.StatusOK || len(p.Plan.Changes) != 1 {
		t.Fatalf("title-only plan: %d %s", status, b)
	}
	e.apply(t, p.Plan.ID)
	if got := string(must(box.FS.ReadFile(newTS + ".meta"))); !strings.Contains(got, "\nNur der Titel\n") {
		t.Errorf("title-only change not applied: %q", got)
	}

	for _, bad := range []string{`"title":"zwei\nZeilen"`, `"title":"  "`} {
		_, status, b := e.plan(t, "/api/v1/media/rename/plan", fmt.Sprintf(`{"path":%q,"newName":"X",%s}`, newTS, bad))
		if code, _, _ := errCode(t, b); status != http.StatusBadRequest || code != "invalid_title" {
			t.Errorf("%s: expected 400 invalid_title, got %d %s", bad, status, b)
		}
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

func TestMedia_CoverArtAlreadyOnDisk(t *testing.T) {
	e := newEnv(t)
	tatortDir := mock.Root + "Tatort/"
	f := e.folder(t, tatortDir)
	_, b := e.do(t, "GET", "/api/v1/media/movies?dir="+url.QueryEscape(tatortDir), "", nil)
	if len(f.Movies) != 1 || !strings.Contains(string(b), `"cover":true`) || strings.Contains(string(b), `"backdrop":true`) {
		t.Fatalf("the Tatort recording has a cover, no backdrop: %s", b)
	}
	ts := f.Movies[0].Filename
	resp, img := e.do(t, "GET", "/api/v1/media/cover?path="+url.QueryEscape(ts), "", nil)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/jpeg" || len(img) == 0 {
		t.Fatalf("cover: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	for _, q := range []string{
		"path=" + url.QueryEscape(ts) + "&kind=backdrop", // none there
		"path=" + url.QueryEscape("/"+bauerTS),           // no cover
		"path=" + url.QueryEscape("/etc/passwd"),
		"path=" + url.QueryEscape(mock.Root+"../../etc/x.ts"),
	} {
		if resp, _ := e.do(t, "GET", "/api/v1/media/cover?"+q, "", nil); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: expected 404, got %d", q, resp.StatusCode)
		}
	}
}

func TestMedia_BatchRenameByScheme(t *testing.T) {
	box := mock.New()
	// Two episodes and a film, as SerienRecorder/Enigma2 name them.
	put := func(base, title, desc string) string {
		box.FS.Put(mock.Root+base+".ts", "recording")
		box.FS.Put(mock.Root+base+".ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\n"+title+"\n"+desc+"\n1696532400\n")
		box.FS.Put(mock.Root+base+".eit", "eit")
		return "/" + mock.Root + base + ".ts"
	}
	e1 := put("20231005 2015 - RTL - Bones", "Bones", "S03E07 - Der Mann im Keller")
	e2 := put("20231012 2015 - RTL - Bones", "Bones", "S03E08")
	film := put("20231020 2015 - ARD - Tatort", "Tatort", "")
	e := newEnvWith(t, box)
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"media.naming.episode":"{title} {season}x{episode:02}[ - {episodeTitle}]"}}`, nil)

	body := fmt.Sprintf(`{"paths":[%q,%q,%q,"/etc/passwd"]}`, e1, e2, film)
	resp, b := e.do(t, "POST", "/api/v1/media/rename/batch/plan", body, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("plan: %d %s", resp.StatusCode, b)
	}
	var out struct {
		Plan *struct {
			ID      string `json:"id"`
			Changes []any  `json:"changes"`
		} `json:"plan"`
		Items []struct {
			After  string `json:"after"`
			Status string `json:"status"`
			Reason string `json:"reason"`
		} `json:"items"`
	}
	json.Unmarshal(b, &out)
	if out.Plan == nil || len(out.Plan.Changes) != 3 || len(out.Items) != 4 {
		t.Fatalf("expected 3 renames and the outside path skipped: %s", b)
	}
	if out.Items[0].After != "Bones 3x07 - Der Mann im Keller" || out.Items[1].After != "Bones 3x08" || out.Items[2].After != "Tatort" {
		t.Errorf("names by the scheme: %+v", out.Items)
	}
	if out.Items[3].Status != "skipped" || out.Items[3].Reason != "outside_folders" {
		t.Errorf("a path outside the recording folders is skipped, not fatal: %+v", out.Items[3])
	}
	if resp, b := e.apply(t, out.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	for _, f := range []string{"Bones 3x07 - Der Mann im Keller.ts", "Bones 3x07 - Der Mann im Keller.eit", "Bones 3x08.ts.meta", "Tatort.ts"} {
		if _, err := box.FS.Lstat(mock.Root + f); err != nil {
			t.Errorf("%s missing after apply", f)
		}
	}

	// Running it again: everything is already named by the scheme.
	body = fmt.Sprintf(`{"paths":[%q]}`, "/"+mock.Root+"Bones 3x08.ts")
	_, b = e.do(t, "POST", "/api/v1/media/rename/batch/plan", body, nil)
	if strings.Contains(string(b), `"plan"`) || !strings.Contains(string(b), `"unchanged"`) {
		t.Errorf("nothing to rename, no plan: %s", b)
	}

	// TMDB completes a film's year on an exact title match only.
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"tmdb.apiKey":"k-1234567890"}}`, nil)
	body = fmt.Sprintf(`{"paths":[%q],"source":"tmdb"}`, "/"+bauerTS)
	_, b = e.do(t, "POST", "/api/v1/media/rename/batch/plan", body, nil)
	if !strings.Contains(string(b), `"after":"Inselherz International"`) {
		t.Errorf("a TV show found by TMDB gets no film year: %s", b)
	}

	// Two recordings that would end up with the same name: the second is kept
	// apart by the day it was recorded, not left out.
	d1 := put("A", "Doppelt", "")
	d2 := put("B", "Doppelt", "")
	body = fmt.Sprintf(`{"paths":[%q,%q]}`, d1, d2)
	_, b = e.do(t, "POST", "/api/v1/media/rename/batch/plan", body, nil)
	if strings.Contains(string(b), `"duplicate_target"`) || !strings.Contains(string(b), `"after":"Doppelt"`) || !strings.Contains(string(b), `"after":"Doppelt (2023-10-0`) {
		t.Errorf("a second recording aiming at the same name gets the day added: %s", b)
	}
	// A third on the same day: the time as well.
	d3 := put("C", "Doppelt", "")
	body = fmt.Sprintf(`{"paths":[%q,%q,%q]}`, d1, d2, d3)
	_, b = e.do(t, "POST", "/api/v1/media/rename/batch/plan", body, nil)
	if !regexp.MustCompile(`"after":"Doppelt \(2023-10-0\d \d{4}\)"`).Match(b) || strings.Contains(string(b), `"duplicate_target"`) {
		t.Errorf("a third gets the time too: %s", b)
	}

	// A broken scheme is refused when saving.
	resp, b = e.do(t, "PATCH", "/api/v1/settings", `{"values":{"media.naming.movie":"{year}"}}`, nil)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), "template_no_title") {
		t.Errorf("a scheme without {title} must be refused: %d %s", resp.StatusCode, b)
	}
}

func TestMedia_BatchRenameIntoFolders(t *testing.T) {
	box := mock.New()
	put := func(base, title, desc string) string {
		box.FS.Put(mock.Root+base+".ts", "recording")
		box.FS.Put(mock.Root+base+".ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\n"+title+"\n"+desc+"\n1696532400\n")
		box.FS.Put(mock.Root+base+".jpg", "cover")
		return "/" + mock.Root + base + ".ts"
	}
	e1 := put("20250506 2310 - SAT_1 - FBI_ Most Wanted - S05E07", "FBI: Most Wanted - S05E07 - Zellenwechsel", "S05E07 - Zellenwechsel")
	film := put("20231020 2015 - ARD - Heat", "Heat", "")
	e := newEnvWith(t, box)
	resp, b := e.do(t, "PATCH", "/api/v1/settings", `{"values":{"media.naming.folderEpisode":"{title}/Staffel {season:02}","media.naming.folderMovie":"Filme"}}`, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("settings: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do(t, "PATCH", "/api/v1/settings", `{"values":{"media.naming.folderMovie":"../raus"}}`, nil); resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), "template_folder") {
		t.Errorf("a folder scheme climbing out must be refused: %d %s", resp.StatusCode, b)
	}

	// Without "folders", nothing moves.
	_, b = e.do(t, "POST", "/api/v1/media/rename/batch/plan", fmt.Sprintf(`{"paths":[%q]}`, film), nil)
	if strings.Contains(string(b), `"folder"`) {
		t.Errorf("no folder unless asked: %s", b)
	}

	_, b = e.do(t, "POST", "/api/v1/media/rename/batch/plan", fmt.Sprintf(`{"paths":[%q,%q],"folders":true}`, e1, film), nil)
	var out struct {
		Plan *struct {
			ID string `json:"id"`
		} `json:"plan"`
		Folders []string `json:"folders"`
		Items   []struct {
			After  string `json:"after"`
			Folder string `json:"folder"`
		} `json:"items"`
	}
	json.Unmarshal(b, &out)
	if out.Plan == nil || out.Items[0].Folder != "FBI - Most Wanted/Staffel 05" || out.Items[1].Folder != "Filme" || len(out.Folders) != 3 {
		t.Fatalf("folders by scheme, the new ones listed: %s", b)
	}
	if resp, b := e.apply(t, out.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	for _, f := range []string{
		"FBI - Most Wanted/Staffel 05/FBI - Most Wanted - S05E07 - Zellenwechsel.ts",
		"FBI - Most Wanted/Staffel 05/FBI - Most Wanted - S05E07 - Zellenwechsel.jpg",
		"Filme/Heat.ts.meta",
	} {
		if _, err := box.FS.Lstat(mock.Root + f); err != nil {
			t.Errorf("%s missing after apply", f)
		}
	}
	if _, err := box.FS.Lstat(strings.TrimPrefix(e1, "/")); err == nil {
		t.Error("the old file must be gone")
	}
}

func TestMedia_SaveCovers(t *testing.T) {
	box := mock.New()
	put := func(base, title string) string {
		box.FS.Put(mock.Root+base+".ts", "recording")
		box.FS.Put(mock.Root+base+".ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\n"+title+"\n\n1696532400\n")
		return "/" + mock.Root + base + ".ts"
	}
	bones := put("Bones", "Bones")
	rookie := put("Rookie", "The Rookie")
	box.FS.Put(mock.Root+"Rookie.jpg", "own cover") // another plugin's: kept
	unknown := put("Unbekannt", "Gibt es nicht")
	e := newEnvWith(t, box)

	if resp, b := e.do(t, "POST", "/api/v1/media/covers/plan", fmt.Sprintf(`{"paths":[%q]}`, bones), nil); resp.StatusCode != http.StatusConflict {
		t.Fatalf("without a TMDB key: %d %s", resp.StatusCode, b)
	}
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"tmdb.apiKey":"k-1234567890"}}`, nil)

	_, b := e.do(t, "POST", "/api/v1/media/covers/plan", fmt.Sprintf(`{"paths":[%q,%q,%q]}`, bones, rookie, unknown), nil)
	var out struct {
		Plan *struct {
			ID string `json:"id"`
		} `json:"plan"`
		Items []struct {
			Status string   `json:"status"`
			Reason string   `json:"reason"`
			Files  []string `json:"files"`
		} `json:"items"`
	}
	json.Unmarshal(b, &out)
	if out.Plan == nil || len(out.Items) != 3 {
		t.Fatalf("plan: %s", b)
	}
	// The mock's pictures are PNGs: a poster, no (JPEG-only) backdrop.
	if it := out.Items[0]; it.Status != "write" || len(it.Files) != 1 || it.Files[0] != "Bones.png" {
		t.Errorf("Bones gets its poster: %+v", it)
	}
	if it := out.Items[1]; it.Status != "has_cover" {
		t.Errorf("an existing cover is never replaced: %+v", it)
	}
	if it := out.Items[2]; it.Status != "skipped" || it.Reason != "no_match" {
		t.Errorf("no poster, nothing written: %+v", it)
	}

	// Someone else writes the file meanwhile: the plan is stale.
	box.FS.Put(mock.Root+"Bones.png", "late")
	if resp, b := e.apply(t, out.Plan.ID); resp.StatusCode == http.StatusOK {
		t.Fatalf("a file appearing after the preview must stop the plan: %s", b)
	}
	box.FS.Remove(mock.Root + "Bones.png")

	_, b = e.do(t, "POST", "/api/v1/media/covers/plan", fmt.Sprintf(`{"paths":[%q]}`, bones), nil)
	json.Unmarshal(b, &out)
	if resp, b := e.apply(t, out.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	data, err := box.FS.ReadFile(mock.Root + "Bones.png")
	if err != nil || http.DetectContentType(data) != "image/png" {
		t.Errorf("the poster is written: %v", err)
	}
	if own, _ := box.FS.ReadFile(mock.Root + "Rookie.jpg"); string(own) != "own cover" {
		t.Error("the other plugin's cover must stay untouched")
	}
}

func TestMedia_BatchRenameSourceConfidenceAndChosenNames(t *testing.T) {
	box := mock.New()
	put := func(base, title, desc string) string {
		box.FS.Put(mock.Root+base+".ts", "recording")
		box.FS.Put(mock.Root+base+".ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\n"+title+"\n"+desc+"\n1696532400\n")
		return "/" + mock.Root + base + ".ts"
	}
	ep := put("20231005 2015 - RTL - Bones", "Bones", "S03E07 - Der Mann im Keller")
	bare := put("20231012 2015 - RTL - Serie", "Eine Serie", "")
	fromName := put("20230409 2142 - SRF - Last Orbit", "20230409 2142 - SRF - Last Orbit - Aufbruch", "")
	film := put("20231020 2015 - ARD - Unbekannter Film", "Unbekannter Film", "")
	e := newEnvWith(t, box)
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"tmdb.apiKey":"k-1234567890"}}`, nil)

	type item struct {
		Path       string `json:"path"`
		After      string `json:"after"`
		Status     string `json:"status"`
		Reason     string `json:"reason"`
		Source     string `json:"source"`
		Confidence string `json:"confidence"`
		Candidates []struct {
			Name   string `json:"name"`
			Source string `json:"source"`
		} `json:"candidates"`
	}
	type result struct {
		Plan  *struct{ ID string } `json:"plan"`
		Items []item               `json:"items"`
	}
	plan := func(body string) result {
		t.Helper()
		resp, b := e.do(t, "POST", "/api/v1/media/rename/batch/plan", body, nil)
		var out result
		if resp.StatusCode != http.StatusOK || json.Unmarshal(b, &out) != nil {
			t.Fatalf("plan: %d %s", resp.StatusCode, b)
		}
		return out
	}

	// Without TMDB first (the mock answers every unknown title with a film).
	out := plan(fmt.Sprintf(`{"paths":[%q,%q,%q]}`, ep, bare, fromName))
	got := out.Items
	if got[0].Source != "metadata" || got[0].Confidence != "sure" {
		t.Errorf("season and episode from the metadata: %+v", got[0])
	}
	if got[1].Source != "metadata" || got[1].Confidence != "unclear" {
		t.Errorf("a bare title is unclear: %+v", got[1])
	}
	if got[2].Source != "filename" || got[2].Confidence != "unclear" || got[2].After != "Last Orbit - Aufbruch" {
		t.Errorf("the title read from the file name: %+v", got[2])
	}
	out = plan(fmt.Sprintf(`{"paths":[%q,%q,%q,%q],"source":"tmdb"}`, ep, bare, fromName, film))
	got = out.Items
	if got[3].Source != "tmdb" || got[3].Confidence != "sure" || got[3].After != "Unbekannter Film (2020)" ||
		len(got[3].Candidates) != 1 || got[3].Candidates[0].Name != "Unbekannter Film" || got[3].Candidates[0].Source != "metadata" || got[0].Source != "metadata" {
		t.Errorf("TMDB's year, the metadata name as the candidate: %+v", got[3])
	}

	// The person picks the metadata candidate for the film, types a name for
	// the bare one, and a name with characters the file system refuses.
	body := fmt.Sprintf(`{"paths":[%q,%q,%q],"source":"tmdb","names":{%q:"Unbekannter Film",%q:"Meine Serie: Folge 1?"}}`, film, bare, ep, film, bare)
	out = plan(body)
	if got = out.Items; got[0].After != "Unbekannter Film" || got[0].Source != "metadata" || got[0].Confidence != "sure" ||
		len(got[0].Candidates) != 1 || got[0].Candidates[0].Name != "Unbekannter Film (2020)" {
		t.Errorf("a chosen candidate keeps its source and offers the other: %+v", got[0])
	}
	if got[1].After != "Meine Serie - Folge 1" || got[1].Source != "manual" || got[1].Confidence != "sure" {
		t.Errorf("a typed name is sanitized and marked manual: %+v", got[1])
	}
	if got[2].After != "Bones - S03E07 - Der Mann im Keller" {
		t.Errorf("rows without a choice keep their name: %+v", got[2])
	}

	// A chosen name goes through the duplicate handling and the name check.
	out = plan(fmt.Sprintf(`{"paths":[%q,%q],"names":{%q:"Gleich",%q:"Gleich"}}`, bare, film, bare, film))
	if out.Items[0].After != "Gleich" || !strings.HasPrefix(out.Items[1].After, "Gleich (2023-") || out.Items[1].Confidence != "unclear" {
		t.Errorf("two equal chosen names are kept apart: %+v", out.Items)
	}
	out = plan(fmt.Sprintf(`{"paths":[%q],"names":{%q:"///"}}`, bare, bare))
	if out.Items[0].Status != "skipped" {
		t.Errorf("a name with nothing left after sanitizing is refused: %+v", out.Items[0])
	}
	// The chosen name is what the plan applies.
	out = plan(fmt.Sprintf(`{"paths":[%q],"names":{%q:"Meine Serie"}}`, bare, bare))
	if resp, b := e.apply(t, out.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	if _, err := box.FS.Lstat(mock.Root + "Meine Serie.ts"); err != nil {
		t.Error("the typed name must be the new file name")
	}
}

func TestMedia_BatchRenameRecognisesTheEpisode(t *testing.T) {
	box := mock.New()
	put := func(base, title, desc string) string {
		box.FS.Put(mock.Root+base+".ts", "recording")
		box.FS.Put(mock.Root+base+".ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\n"+title+"\n"+desc+"\n1696532400\n")
		return "/" + mock.Root + base + ".ts"
	}
	byTitle := put("20231005 2015 - RTL - Bones a", "Bones", "Der Mann im Keller. Brennan ermittelt.")
	byNumber := put("20231006 2015 - RTL - Bones b", "Bones", "Folge 8")
	ambiguous := put("20231007 2015 - RTL - Bones c", "Bones", "Folge 7")
	nothing := put("20231008 2015 - RTL - Bones d", "Bones", "Eine neue Ermittlung.")
	viaTVmaze := put("20231009 2015 - ARD - Tatort", "Tatort", "Borowski und das Haus am Meer. Kiel.")
	e := newEnvWith(t, box)
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"tmdb.apiKey":"k-1234567890"}}`, nil)

	type item struct {
		Path       string `json:"path"`
		After      string `json:"after"`
		Source     string `json:"source"`
		Confidence string `json:"confidence"`
		Candidates []struct {
			Name   string `json:"name"`
			Source string `json:"source"`
		} `json:"candidates"`
		Show *struct {
			Source string `json:"source"`
			ID     int64  `json:"id"`
			Name   string `json:"name"`
			Manual bool   `json:"manual"`
		} `json:"show"`
	}
	plan := func(body string) []item {
		t.Helper()
		resp, b := e.do(t, "POST", "/api/v1/media/rename/batch/plan", body, nil)
		var out struct{ Items []item }
		if resp.StatusCode != http.StatusOK || json.Unmarshal(b, &out) != nil {
			t.Fatalf("plan: %d %s", resp.StatusCode, b)
		}
		return out.Items
	}
	paths := fmt.Sprintf(`[%q,%q,%q,%q,%q]`, byTitle, byNumber, ambiguous, nothing, viaTVmaze)

	got := plan(`{"paths":` + paths + `,"source":"tmdb"}`)
	if g := got[0]; g.After != "Bones - S03E07 - Der Mann im Keller" || g.Source != "tmdb" || g.Confidence != "sure" ||
		g.Show == nil || g.Show.ID != 1004 || g.Show.Source != "tmdb" {
		t.Errorf("episode title in the guide text: %+v", g)
	}
	if g := got[1]; g.After != "Bones - S03E08 - Das Mädchen im Brunnen" || g.Source != "tmdb" || g.Confidence != "likely" {
		t.Errorf("'Folge 8' is a clear match, not a sure one: %+v", g)
	}
	if g := got[2]; g.After != "Bones" || g.Confidence != "unclear" || len(g.Candidates) < 2 ||
		g.Candidates[0].Source != "tmdb" || !strings.HasPrefix(g.Candidates[0].Name, "Bones - S0") {
		t.Errorf("'Folge 7' is in two seasons: unclear, both offered: %+v", g)
	}
	if g := got[3]; !strings.HasPrefix(g.After, "Bones (2023-") || g.Confidence != "unclear" || len(g.Candidates) != 0 || g.Show == nil {
		t.Errorf("nothing to go by stays unclear, with the show to correct: %+v", g)
	}
	if g := got[4]; g.After != "Tatort - S2026E30 - Borowski und das Haus am Meer" || g.Source != "tvmaze" || g.Confidence != "sure" {
		t.Errorf("TVmaze as the second source: %+v", g)
	}

	// Without the TMDB source nothing is looked up.
	if g := plan(`{"paths":` + paths + `}`)[0]; g.After != "Bones" || g.Show != nil {
		t.Errorf("metadata only: %+v", g)
	}

	// The person picks one of the offered episodes.
	pick := got[2].Candidates[0].Name
	if g := plan(fmt.Sprintf(`{"paths":%s,"source":"tmdb","names":{%q:%q}}`, paths, ambiguous, pick))[2]; g.After != pick || g.Source != "tmdb" {
		t.Errorf("a chosen candidate keeps its source: %+v", g)
	}

	// Searching shows to correct a match, then telling it the title is no show on TMDB.
	resp, b := e.do(t, "POST", "/api/v1/media/rename/shows", `{"title":"Bones"}`, nil)
	var found struct {
		Results []struct {
			Source string `json:"source"`
			ID     int64  `json:"id"`
		} `json:"results"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal(b, &found) != nil || len(found.Results) != 1 || found.Results[0].ID != 1004 {
		t.Fatalf("show search: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do(t, "POST", "/api/v1/media/rename/shows/match", `{"title":"Bones","source":"tmdb","id":0}`, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("match: %d %s", resp.StatusCode, b)
	}
	if g := plan(`{"paths":` + paths + `,"source":"tmdb"}`)[0]; g.After != "Bones" || g.Show != nil {
		t.Errorf("'no show on TMDB' is remembered: %+v", g)
	}
	// A show the person chose is used, and marked as chosen; forgetting it searches again.
	e.do(t, "POST", "/api/v1/media/rename/shows/match", `{"title":"Bones","source":"tmdb","id":1004,"name":"Bones - Die Knochenjägerin"}`, nil)
	if g := plan(`{"paths":` + paths + `,"source":"tmdb"}`)[0]; g.After != "Bones - S03E07 - Der Mann im Keller" || g.Show == nil || !g.Show.Manual {
		t.Errorf("a chosen show: %+v", g)
	}
	e.do(t, "POST", "/api/v1/media/rename/shows/match", `{"title":"Bones","source":"tmdb","forget":true}`, nil)
	if g := plan(`{"paths":` + paths + `,"source":"tmdb"}`)[0]; g.Show == nil || g.Show.Manual {
		t.Errorf("forgotten, found again by search: %+v", g)
	}
	for _, bad := range []string{`{"title":"","source":"tmdb","id":1,"name":"x"}`, `{"title":"Bones","source":"plex","id":1,"name":"x"}`, `{"title":"Bones","source":"tmdb","id":5}`, `{"title":"Bones","source":"tmdb","id":-1}`} {
		if resp, _ := e.do(t, "POST", "/api/v1/media/rename/shows/match", bad, nil); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s must be refused, got %d", bad, resp.StatusCode)
		}
	}
}

func TestMedia_UndoBatchRename(t *testing.T) {
	box := mock.New()
	put := func(base, title, desc string) string {
		box.FS.Put(mock.Root+base+".ts", "recording")
		box.FS.Put(mock.Root+base+".ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\n"+title+"\n"+desc+"\n1696532400\n")
		box.FS.Put(mock.Root+base+".eit", "eit")
		return "/" + mock.Root + base + ".ts"
	}
	e1 := put("20231005 2015 - RTL - Bones", "Bones", "S03E07 - Der Mann im Keller")
	e2 := put("20231012 2015 - RTL - Bones", "Bones", "S03E08")
	e := newEnvWith(t, box)
	exists := func(name string) bool { _, err := box.FS.Lstat(mock.Root + name); return err == nil }
	rename := func() {
		t.Helper()
		_, b := e.do(t, "POST", "/api/v1/media/rename/batch/plan", fmt.Sprintf(`{"paths":[%q,%q]}`, e1, e2), nil)
		var out struct{ Plan struct{ ID string } }
		json.Unmarshal(b, &out)
		if resp, b := e.apply(t, out.Plan.ID); resp.StatusCode != http.StatusOK {
			t.Fatalf("apply: %d %s", resp.StatusCode, b)
		}
	}
	type batch struct {
		Batch *struct {
			ID         int64 `json:"id"`
			Recordings int   `json:"recordings"`
			Files      int   `json:"files"`
		} `json:"batch"`
	}
	latest := func() batch {
		t.Helper()
		_, b := e.do(t, "GET", "/api/v1/media/rename/undo", "", nil)
		var out batch
		json.Unmarshal(b, &out)
		return out
	}

	if latest().Batch != nil {
		t.Fatal("nothing to undo before a rename")
	}
	rename()
	got := latest()
	if got.Batch == nil || got.Batch.Recordings != 2 || got.Batch.Files != 6 {
		t.Fatalf("the rename can be undone: %+v", got.Batch)
	}
	id := got.Batch.ID
	body := fmt.Sprintf(`{"id":%d}`, id)

	// A file written to since: refused as a whole, nothing planned.
	var after string
	for _, p := range box.FS.Paths() {
		if strings.Contains(p, "Der Mann im Keller") && strings.HasSuffix(p, ".ts") {
			after = p
		}
	}
	if after == "" {
		t.Fatalf("renamed recording not found in %v", box.FS.Paths())
	}
	box.FS.Put(after, "recording grown")
	resp, b := e.do(t, "POST", "/api/v1/media/rename/undo/plan", body, nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "undo_changed") || !strings.Contains(string(b), `"changed"`) {
		t.Fatalf("a changed file refuses the undo: %d %s", resp.StatusCode, b)
	}
	box.FS.Put(after, "recording")

	// The old name taken by something else.
	box.FS.Put(mock.Root+"20231005 2015 - RTL - Bones.eit", "other")
	resp, b = e.do(t, "POST", "/api/v1/media/rename/undo/plan", body, nil)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "name_taken") {
		t.Fatalf("a taken old name refuses the undo: %d %s", resp.StatusCode, b)
	}
	box.FS.Remove(mock.Root + "20231005 2015 - RTL - Bones.eit")

	// Unknown id.
	if resp, _ := e.do(t, "POST", "/api/v1/media/rename/undo/plan", `{"id":99999}`, nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown batch: %d", resp.StatusCode)
	}

	// Files the recording got since the rename (a cut list from watching it,
	// Kodi's .nfo) go back with it instead of being left under the new name.
	newBase := strings.TrimSuffix(after, ".ts")
	box.FS.Put(newBase+".ts.cuts", "cuts")
	box.FS.Put(newBase+".nfo", "<episodedetails/>")

	resp, b = e.do(t, "POST", "/api/v1/media/rename/undo/plan", body, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("undo plan: %d %s", resp.StatusCode, b)
	}
	var plan struct {
		Items []struct{ Before, After string } `json:"items"`
		Plan  struct{ ID string }              `json:"plan"`
	}
	json.Unmarshal(b, &plan)
	if len(plan.Items) != 2 || plan.Items[0].After == "" || plan.Plan.ID == "" {
		t.Fatalf("undo preview lists both recordings: %s", b)
	}
	if exists("20231005 2015 - RTL - Bones.ts") {
		t.Fatal("previewing changes nothing")
	}
	if resp, b := e.apply(t, plan.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("undo apply: %d %s", resp.StatusCode, b)
	}
	for _, f := range []string{"20231005 2015 - RTL - Bones.ts", "20231005 2015 - RTL - Bones.eit", "20231012 2015 - RTL - Bones.ts.meta", "20231005 2015 - RTL - Bones.ts.cuts", "20231005 2015 - RTL - Bones.nfo"} {
		if !exists(f) {
			t.Errorf("%s not back after undo", f)
		}
	}
	if latest().Batch != nil {
		t.Error("an undone rename is offered no more")
	}
	if resp, b := e.do(t, "POST", "/api/v1/media/rename/undo/plan", body, nil); resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), "undo_done") {
		t.Errorf("undoing twice: %d %s", resp.StatusCode, b)
	}

	// A recording that is gone refuses a second rename's undo.
	rename()
	box.FS.Remove(after)
	if resp, b := e.do(t, "POST", "/api/v1/media/rename/undo/plan", fmt.Sprintf(`{"id":%d}`, latest().Batch.ID), nil); resp.StatusCode != http.StatusConflict || !strings.Contains(string(b), `"missing"`) {
		t.Errorf("a missing file refuses the undo: %d %s", resp.StatusCode, b)
	}
}

func TestMedia_BatchRenameAskTheAIForUnclearRows(t *testing.T) {
	box := mock.New()
	put := func(base, title, desc string) string {
		box.FS.Put(mock.Root+base+".ts", "recording")
		box.FS.Put(mock.Root+base+".ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\n"+title+"\n"+desc+"\n1696532400\n")
		return "/" + mock.Root + base + ".ts"
	}
	sure := put("20231005 2015 - RTL - Bones a", "Bones", "S03E07 - Der Mann im Keller")
	ambiguous := put("20231007 2015 - RTL - Bones c", "Bones", "Folge 7")
	nothing := put("20231008 2015 - RTL - Bones d", "Bones", "Eine neue Ermittlung.")
	e := newEnvWith(t, box)
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"tmdb.apiKey":"k-1234567890"}}`, nil)
	paths := fmt.Sprintf(`[%q,%q,%q]`, sure, ambiguous, nothing)

	type item struct {
		After      string `json:"after"`
		Status     string `json:"status"`
		Source     string `json:"source"`
		Confidence string `json:"confidence"`
		Candidates []struct {
			Name   string `json:"name"`
			Source string `json:"source"`
		} `json:"candidates"`
		AI json.RawMessage `json:"ai"`
	}
	plan := func(body string) (int, []item, []byte) {
		t.Helper()
		resp, b := e.do(t, "POST", "/api/v1/media/rename/batch/plan", body, nil)
		var out struct{ Items []item }
		json.Unmarshal(b, &out)
		return resp.StatusCode, out.Items, b
	}

	// Never on its own: a plan without the flag does not ask.
	if _, got, _ := plan(`{"paths":` + paths + `,"source":"tmdb"}`); got[1].AI != nil || got[1].Source == "ai" {
		t.Fatalf("the AI must only be asked when requested: %+v", got[1])
	}

	// Without a provider the request is refused with a clear code.
	if status, _, b := plan(`{"paths":` + paths + `,"source":"tmdb","ai":true}`); status != http.StatusConflict {
		t.Fatalf("no provider: %d %s", status, b)
	}
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"ai.openai.apiKey":"sk-test"}}`, nil)

	status, got, b := plan(`{"paths":` + paths + `,"source":"tmdb","ai":true}`)
	if status != http.StatusOK {
		t.Fatalf("%d %s", status, b)
	}
	if got[0].AI != nil || got[0].Source != "metadata" || got[0].Confidence != "sure" {
		t.Errorf("a sure row is never sent: %+v", got[0])
	}
	g := got[1]
	if g.Source != "ai" || g.AI == nil || g.Confidence != "likely" || !strings.HasPrefix(g.After, "Bones - S0") {
		t.Errorf("an unclear row gets the AI's name, never 'sure': %+v", g)
	}
	if len(g.Candidates) == 0 || g.Candidates[0].Name != "Bones" {
		t.Errorf("the name from before stays offered: %+v", g.Candidates)
	}
	if got[2].AI != nil || got[2].Confidence != "unclear" {
		t.Errorf("a row the AI leaves open stays unclear: %+v", got[2])
	}

	// Planning again with the answers sent back does not ask again (the
	// budget at zero would refuse a new call) and keeps the row.
	var ans struct {
		Items []struct {
			Path string
			AI   json.RawMessage
		}
	}
	json.Unmarshal(b, &ans)
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"ai.dailyTokens":0}}`, nil)
	body := fmt.Sprintf(`{"paths":%s,"source":"tmdb","aiAnswers":{%q:%s}}`, paths, ans.Items[1].Path, ans.Items[1].AI)
	if status, again, b := plan(body); status != http.StatusOK || again[1].Source != "ai" || again[1].After != g.After {
		t.Fatalf("answers sent back: %d %s", status, b)
	}
	// The person takes the original name: its source comes back.
	body = fmt.Sprintf(`{"paths":%s,"source":"tmdb","aiAnswers":{%q:%s},"names":{%q:"Bones"}}`, paths, ans.Items[1].Path, ans.Items[1].AI, ambiguous)
	if _, again, _ := plan(body); again[1].After != "Bones" || again[1].Source != "metadata" {
		t.Errorf("not accepting the AI's name: %+v", again[1])
	}
	// A new question with the daily budget spent is refused.
	if status, _, b := plan(`{"paths":` + paths + `,"source":"tmdb","ai":true}`); status != http.StatusTooManyRequests {
		t.Fatalf("budget: %d %s", status, b)
	}
	// Answers that are not usable fields change nothing.
	body = fmt.Sprintf(`{"paths":%s,"aiAnswers":{%q:{"fields":{"title":"","season":-1},"reason":"x"}}}`, paths, ambiguous)
	if _, bad, _ := plan(body); bad[1].Source == "ai" {
		t.Errorf("invalid fields must be ignored: %+v", bad[1])
	}
}

func TestMedia_RenameWarnsAboutCharactersFatDisksRefuse(t *testing.T) {
	e := newEnv(t)
	p, status, b := e.plan(t, "/api/v1/media/rename/plan", fmt.Sprintf(`{"path":%q,"newName":"Wer wird Millionär? - Folge: 7"}`, "/"+bauerTS))
	if status != http.StatusOK || !strings.Contains(string(b), `"media.nameChars"`) || !strings.Contains(string(b), "?:") {
		t.Fatalf("the preview must warn about ? and :, got %d %s", status, b)
	}
	// A warning does not block: the rename still applies.
	if resp, b := e.apply(t, p.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	e = newEnv(t)
	_, _, b = e.plan(t, "/api/v1/media/rename/plan", fmt.Sprintf(`{"path":%q,"newName":"Inselherz - Folge 7"}`, "/"+bauerTS))
	if strings.Contains(string(b), "media.nameChars") {
		t.Errorf("a plain name must not warn: %s", b)
	}
}

func TestMedia_MoveIntoAFolder(t *testing.T) {
	box := mock.New()
	put := func(rel string) string {
		box.FS.Put(mock.Root+rel+".ts", "recording")
		box.FS.Put(mock.Root+rel+".ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\nTitle\n\n1696532400\n")
		box.FS.Put(mock.Root+rel+".eit", "eit")
		return "/" + mock.Root + rel + ".ts"
	}
	heat := put("20231020 2015 - ARD - Heat")
	bones := put("Serien/20231005 2015 - RTL - Bones")
	e := newEnvWith(t, box)
	exists := func(rel string) bool { _, err := box.FS.Lstat(mock.Root + rel); return err == nil }
	root := strings.TrimSuffix(mock.Root, "/")

	var folders struct {
		Roots   []string `json:"roots"`
		Folders []string `json:"folders"`
	}
	resp, b := e.do(t, "GET", "/api/v1/media/folders", "", nil)
	json.Unmarshal(b, &folders)
	if resp.StatusCode != http.StatusOK || !slices.Contains(folders.Folders, root) || !slices.Contains(folders.Folders, root+"/Serien") {
		t.Fatalf("folders: %d %s", resp.StatusCode, b)
	}

	type moveResp struct {
		Plan *struct {
			ID      string `json:"id"`
			Changes []struct {
				Type string `json:"type"`
			} `json:"changes"`
		} `json:"plan"`
		Folders []string `json:"folders"`
		Items   []struct {
			Status string `json:"status"`
			Reason string `json:"reason"`
			Files  int    `json:"files"`
		} `json:"items"`
	}
	move := func(dir string, paths ...string) (moveResp, int, []byte) {
		t.Helper()
		q, _ := json.Marshal(map[string]any{"paths": paths, "dir": dir})
		resp, b := e.do(t, "POST", "/api/v1/media/move/plan", string(q), nil)
		var out moveResp
		json.Unmarshal(b, &out)
		return out, resp.StatusCode, b
	}

	// Outside the recording folders, through "..", or into a hidden folder: refused.
	for _, dir := range []string{"/etc", root + "/../..", root + "/.Trash", root + "/a\x01b"} {
		if _, code, b := move(dir, heat); code != http.StatusBadRequest {
			t.Errorf("%q must be refused: %d %s", dir, code, b)
		}
	}
	// Into its own folder: nothing to do, no plan.
	if out, code, b := move(root, heat); code != http.StatusOK || out.Plan != nil || out.Items[0].Status != "unchanged" {
		t.Errorf("already there: %d %s", code, b)
	}

	// Into a new folder two levels deep: both folders made, every file along.
	out, code, b := move(root+"/Filme/Krimi", heat, bones)
	if code != http.StatusOK || out.Plan == nil || len(out.Folders) != 2 || out.Items[0].Files != 3 || out.Items[1].Status != "move" {
		t.Fatalf("move plan: %d %s", code, b)
	}
	if exists("Filme") {
		t.Fatal("the preview must not make a folder")
	}
	if resp, b := e.apply(t, out.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	for _, f := range []string{"Filme/Krimi/20231020 2015 - ARD - Heat.ts", "Filme/Krimi/20231020 2015 - ARD - Heat.eit", "Filme/Krimi/20231005 2015 - RTL - Bones.ts.meta"} {
		if !exists(f) {
			t.Errorf("%s missing after the move", f)
		}
	}
	if exists("20231020 2015 - ARD - Heat.ts") || exists("Serien/20231005 2015 - RTL - Bones.ts") {
		t.Error("the old files must be gone")
	}

	// A recording of the same name there already: skipped, the rest moves.
	again := put("20231020 2015 - ARD - Heat")
	if out, _, b := move(root+"/Filme/Krimi", again); out.Plan != nil || out.Items[0].Reason != "target_exists" {
		t.Errorf("name taken: %s", b)
	}

	// The move can be undone like a batch rename.
	var undo struct {
		Batch *struct {
			ID         int64  `json:"id"`
			Kind       string `json:"kind"`
			Recordings int    `json:"recordings"`
		} `json:"batch"`
	}
	_, b = e.do(t, "GET", "/api/v1/media/rename/undo", "", nil)
	json.Unmarshal(b, &undo)
	if undo.Batch == nil || undo.Batch.Kind != "move" || undo.Batch.Recordings != 2 {
		t.Fatalf("undoable move: %s", b)
	}
	box.FS.Remove(strings.TrimPrefix(again, "/")) // the old name must be free again
	box.FS.Remove(strings.TrimPrefix(again, "/") + ".meta")
	box.FS.Remove(strings.TrimSuffix(strings.TrimPrefix(again, "/"), ".ts") + ".eit")
	resp, b = e.do(t, "POST", "/api/v1/media/rename/undo/plan", fmt.Sprintf(`{"id":%d}`, undo.Batch.ID), nil)
	var up struct{ Plan struct{ ID string } }
	json.Unmarshal(b, &up)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("undo plan: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.apply(t, up.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("undo apply: %d %s", resp.StatusCode, b)
	}
	if !exists("20231020 2015 - ARD - Heat.ts") || !exists("Serien/20231005 2015 - RTL - Bones.eit") || exists("Filme/Krimi") {
		t.Errorf("after the undo: %v", box.FS.Paths())
	}
}

// A NAS share (or another disk) under the recording folders: a move is a rename,
// which cannot cross file systems, so the preview refuses it instead of the
// apply failing with EXDEV.
func TestMedia_MoveOntoAnotherFileSystem(t *testing.T) {
	box := mock.New()
	put := func(rel string) string {
		box.FS.Put(mock.Root+rel+".ts", "recording")
		box.FS.Put(mock.Root+rel+".ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\nTitle\n\n1696532400\n")
		return "/" + mock.Root + rel + ".ts"
	}
	heat := put("20231020 2015 - ARD - Heat")
	bones := put("20231005 2015 - RTL - Bones")
	onNAS := put("nas/20231101 2015 - RTL - Lost")
	root := strings.TrimSuffix(mock.Root, "/")
	box.FS.SetMount("/"+root+"/nas", "nas")
	box.FS.Put(mock.Root+"nas/Filme/.keep", "")
	box.FS.Put(mock.Root+"Filme/.keep", "")
	e := newEnvWith(t, box)
	exists := func(rel string) bool { _, err := box.FS.Lstat(mock.Root + rel); return err == nil }

	type moveResp struct {
		Plan *struct {
			ID string `json:"id"`
		} `json:"plan"`
		Items []struct {
			Status string `json:"status"`
			Reason string `json:"reason"`
		} `json:"items"`
	}
	move := func(dir string, paths ...string) (moveResp, []byte) {
		t.Helper()
		q, _ := json.Marshal(map[string]any{"paths": paths, "dir": dir})
		resp, b := e.do(t, "POST", "/api/v1/media/move/plan", string(q), nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("move plan %s: %d %s", dir, resp.StatusCode, b)
		}
		var out moveResp
		json.Unmarshal(b, &out)
		return out, b
	}

	// Onto the share, into a folder there or a new one: refused in the preview, no plan.
	for _, dir := range []string{root + "/nas", root + "/nas/Filme", root + "/nas/Neu/Krimi"} {
		if out, b := move(dir, heat); out.Plan != nil || out.Items[0].Status != "skipped" || out.Items[0].Reason != "other_filesystem" {
			t.Errorf("onto the share (%s): %s", dir, b)
		}
	}
	// Off the share onto the disk: the same.
	if out, b := move(root+"/Filme", onNAS); out.Plan != nil || out.Items[0].Reason != "other_filesystem" {
		t.Errorf("off the share: %s", b)
	}
	// A mixed choice: the one on the share is skipped, the other moves.
	out, b := move(root+"/Filme", heat, onNAS)
	if out.Plan == nil || out.Items[0].Status != "move" || out.Items[1].Reason != "other_filesystem" {
		t.Fatalf("mixed: %s", b)
	}
	if resp, b := e.apply(t, out.Plan.ID); resp.StatusCode != http.StatusOK || !exists("Filme/20231020 2015 - ARD - Heat.ts") || !exists("nas/20231101 2015 - RTL - Lost.ts") {
		t.Fatalf("mixed apply: %d %s", resp.StatusCode, b)
	}
	// On the same share a move still works.
	if out, b := move(root+"/nas/Filme", onNAS); out.Plan == nil || out.Items[0].Status != "move" {
		t.Errorf("within the share: %s", b)
	}

	// The target becomes another mount between preview and apply (a share mounted
	// there meanwhile): the apply refuses, nothing moves, no folder is made.
	out, b = move(root+"/Spaeter/X", bones)
	if out.Plan == nil {
		t.Fatalf("plan before the mount: %s", b)
	}
	box.FS.SetMount("/"+root+"/Spaeter", "nas2")
	box.FS.Put(mock.Root+"Spaeter/.keep", "")
	if resp, _ := e.apply(t, out.Plan.ID); resp.StatusCode == http.StatusOK {
		t.Error("the apply must refuse a move onto another mount")
	}
	if !exists("20231005 2015 - RTL - Bones.ts") || exists("Spaeter/X") {
		t.Errorf("nothing may have changed: %v", box.FS.Paths())
	}
}

// What the preview saw stays true at apply: a share unmounted in between, or a
// folder made by somebody else, makes the plan stale (Codex review, rc113).
func TestMedia_MovePlanGoesStaleWhenTheMountsOrFoldersChange(t *testing.T) {
	setup := func() (*mock.Client, *env, string, string) {
		box := mock.New()
		box.FS.Put(mock.Root+"nas/20231101 2015 - RTL - Lost.ts", "recording")
		box.FS.Put(mock.Root+"nas/20231102 2015 - RTL - Lost2.ts", "recording")
		box.FS.Put(mock.Root+"nas/Filme/.keep", "")
		root := strings.TrimSuffix(mock.Root, "/")
		box.FS.SetMount("/"+root+"/nas", "nas")
		return box, newEnvWith(t, box), root, "/" + mock.Root + "nas/20231101 2015 - RTL - Lost.ts"
	}
	plan := func(e *env, dir, p string) string {
		t.Helper()
		q, _ := json.Marshal(map[string]any{"paths": []string{p}, "dir": dir})
		resp, b := e.do(t, "POST", "/api/v1/media/move/plan", string(q), nil)
		var out struct{ Plan *struct{ ID string } }
		json.Unmarshal(b, &out)
		if resp.StatusCode != http.StatusOK || out.Plan == nil {
			t.Fatalf("plan: %d %s", resp.StatusCode, b)
		}
		return out.Plan.ID
	}

	// Within the share; the share is unmounted before the confirm, so both ends
	// would now be the local disk (the old same-mount check alone passed).
	box, e, root, lost := setup()
	id := plan(e, root+"/nas/Filme", lost)
	box.FS.SetMount("/"+root+"/nas", "mem")
	if resp, _ := e.apply(t, id); resp.StatusCode == http.StatusOK {
		t.Error("a share unmounted since the preview must make the plan stale")
	}
	if _, err := box.FS.Lstat(mock.Root + "nas/20231101 2015 - RTL - Lost.ts"); err != nil {
		t.Error("nothing may have moved")
	}

	// A folder the preview said it would make is made by somebody else first.
	box, e, root, lost = setup()
	id = plan(e, root+"/nas/Neu", lost)
	box.FS.Put(mock.Root+"nas/Neu/.keep", "")
	if resp, _ := e.apply(t, id); resp.StatusCode == http.StatusOK {
		t.Error("a folder made since the preview must make the plan stale")
	}
	if _, err := box.FS.Lstat(mock.Root + "nas/20231101 2015 - RTL - Lost.ts"); err != nil {
		t.Error("nothing may have moved")
	}
}

// Ordinary video files (.mp4, .mkv) are moved like a recording, the file alone
// (docs/PLAN_RC113_FEEDBACK.md, M3a); everything else for them is refused.
func TestMedia_MoveAnOrdinaryVideoFile(t *testing.T) {
	box := mock.New()
	box.FS.Put(mock.Root+"Film.mp4", "video")
	box.FS.Put(mock.Root+"Film.ts", "recording")
	box.FS.Put(mock.Root+"Film.ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\nFilm\n\n1696532400\n")
	box.FS.Put(mock.Root+"Film.jpg", "poster")
	box.FS.Put(mock.Root+"Clip.MKV", "video")
	box.FS.Put(mock.Root+"Frei.avi", "video")
	box.FS.Put(mock.Root+"Neu/Clip.MKV", "taken")
	e := newEnvWith(t, box)
	root := strings.TrimSuffix(mock.Root, "/")
	exists := func(rel string) bool { _, err := box.FS.Lstat(mock.Root + rel); return err == nil }
	abs := func(rel string) string { return "/" + mock.Root + rel }

	// The list says what each file is.
	var list struct {
		Movies []struct {
			Filename string `json:"filename"`
			Kind     string `json:"kind"`
			Format   string `json:"format"`
		} `json:"movies"`
	}
	_, b := e.do(t, "GET", "/api/v1/media/movies", "", nil)
	json.Unmarshal(b, &list)
	kinds := map[string]string{}
	for _, m := range list.Movies {
		kinds[path.Base(m.Filename)] = m.Kind + "/" + m.Format
	}
	if kinds["Film.mp4"] != "video/MP4" || kinds["Clip.MKV"] != "video/MKV" || kinds["Film.ts"] != "recording/" {
		t.Errorf("kinds: %v", kinds)
	}

	type moveResp struct {
		Plan *struct {
			ID string `json:"id"`
		} `json:"plan"`
		Items []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
			Reason string `json:"reason"`
			Files  int    `json:"files"`
		} `json:"items"`
	}
	move := func(dir string, paths ...string) (moveResp, int, []byte) {
		t.Helper()
		q, _ := json.Marshal(map[string]any{"paths": paths, "dir": dir})
		resp, b := e.do(t, "POST", "/api/v1/media/move/plan", string(q), nil)
		var out moveResp
		json.Unmarshal(b, &out)
		return out, resp.StatusCode, b
	}

	// The mp4 alone moves: the same-stem recording, its meta and the shared poster stay.
	out, code, b := move(root+"/Filme", abs("Film.mp4"))
	if code != http.StatusOK || out.Plan == nil || out.Items[0].Status != "move" || out.Items[0].Files != 1 || out.Items[0].Name != "Film.mp4" {
		t.Fatalf("plan: %d %s", code, b)
	}
	if exists("Filme") {
		t.Fatal("the preview must not make a folder")
	}
	if resp, b := e.apply(t, out.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	if !exists("Filme/Film.mp4") || exists("Film.mp4") || !exists("Film.ts") || !exists("Film.ts.meta") || !exists("Film.jpg") || exists("Filme/Film.ts") {
		t.Errorf("only the video file may have moved: %v", box.FS.Paths())
	}

	// The same stem in several formats stays distinct: moving the recording leaves the video.
	box.FS.Put(mock.Root+"Film.mp4", "video again")
	if out, _, b := move(root+"/Filme", abs("Film.ts")); out.Plan == nil || out.Items[0].Files != 2 { // the .ts and its .meta; the shared poster stays with the video
		t.Errorf("the recording moves with its own files: %s", b)
	}

	// A name taken there, a format that is not supported, a file already there, a missing file.
	if out, _, b := move(root+"/Neu", abs("Clip.MKV")); out.Plan != nil || out.Items[0].Reason != "target_exists" {
		t.Errorf("name taken: %s", b)
	}
	if out, _, b := move(root+"/Filme", abs("Frei.avi")); out.Plan != nil || out.Items[0].Reason != "not_a_recording" {
		t.Errorf("avi is not supported yet: %s", b)
	}
	if out, _, b := move(root, abs("Film.mp4")); out.Plan != nil || out.Items[0].Status != "unchanged" {
		t.Errorf("already there: %s", b)
	}
	if out, _, b := move(root+"/Filme", abs("Nichts.mp4")); out.Plan != nil || out.Items[0].Reason != "not_a_recording" {
		t.Errorf("missing: %s", b)
	}

	// A mixed choice (a recording, two videos, an avi): what can move moves, the rest says why.
	out, _, b = move(root+"/Gemischt", abs("Film.ts"), abs("Film.mp4"), abs("Clip.MKV"), abs("Frei.avi"))
	if out.Plan == nil || out.Items[0].Status != "move" || out.Items[1].Status != "move" || out.Items[2].Status != "move" || out.Items[3].Reason != "not_a_recording" {
		t.Fatalf("mixed: %s", b)
	}
	if resp, b := e.apply(t, out.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("mixed apply: %d %s", resp.StatusCode, b)
	}
	if !exists("Gemischt/Film.mp4") || !exists("Gemischt/Clip.MKV") || !exists("Gemischt/Film.ts.meta") || !exists("Frei.avi") {
		t.Errorf("after the mixed move: %v", box.FS.Paths())
	}

	// The move can be undone.
	var undo struct {
		Batch *struct {
			ID         int64 `json:"id"`
			Recordings int   `json:"recordings"`
		} `json:"batch"`
	}
	_, b = e.do(t, "GET", "/api/v1/media/rename/undo", "", nil)
	json.Unmarshal(b, &undo)
	if undo.Batch == nil || undo.Batch.Recordings != 3 {
		t.Fatalf("undoable move: %s", b)
	}
	resp, b := e.do(t, "POST", "/api/v1/media/rename/undo/plan", fmt.Sprintf(`{"id":%d}`, undo.Batch.ID), nil)
	var up struct{ Plan struct{ ID string } }
	json.Unmarshal(b, &up)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("undo plan: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.apply(t, up.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("undo apply: %d %s", resp.StatusCode, b)
	}
	if !exists("Film.mp4") || !exists("Clip.MKV") || !exists("Film.ts") || exists("Gemischt") {
		t.Errorf("after the undo: %v", box.FS.Paths())
	}
}

// Trash and restore of an ordinary video file (M3b): the file alone, as
// "x.mp4.trash"; a recording with the same stem and the old ".ts.trash" are
// not touched.
func TestMedia_TrashAndRestoreAnOrdinaryVideoFile(t *testing.T) {
	box := mock.New()
	box.FS.Put(mock.Root+"Film.mp4", "video")
	box.FS.Put(mock.Root+"Film.ts", "recording")
	box.FS.Put(mock.Root+"Film.ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\nFilm\n\n1696532400\n")
	box.FS.Put(mock.Root+"Film.jpg", "poster")
	box.FS.Put(mock.Root+"Alt.ts", "old")
	box.FS.Put(mock.Root+"Sub/Clip.MKV", "mkv")
	e := newEnvWith(t, box)
	exists := func(rel string) bool { _, err := box.FS.Lstat(mock.Root + rel); return err == nil }
	abs := func(rel string) string { return "/" + mock.Root + rel }
	planOf := func(path, body string) (int, string, []byte) {
		t.Helper()
		resp, b := e.do(t, "POST", path, body, nil)
		var out struct{ Plan struct{ ID string } }
		json.Unmarshal(b, &out)
		return resp.StatusCode, out.Plan.ID, b
	}

	// The preview changes nothing; the apply renames the file alone.
	code, id, b := planOf("/api/v1/media/trash/plan", `{"paths":["`+abs("Film.mp4")+`","`+abs("Sub/Clip.MKV")+`","`+abs("Alt.ts")+`"]}`)
	if code != http.StatusOK || !exists("Film.mp4") {
		t.Fatalf("trash plan: %d %s", code, b)
	}
	if resp, b := e.apply(t, id); resp.StatusCode != http.StatusOK {
		t.Fatalf("trash apply: %d %s", resp.StatusCode, b)
	}
	if exists("Film.mp4") || !exists("Film.mp4.trash") || !exists("Sub/Clip.MKV.trash") || !exists("Alt.ts.trash") || !exists("Film.ts") || !exists("Film.ts.meta") || !exists("Film.jpg") {
		t.Fatalf("after the trash: %v", box.FS.Paths())
	}

	// The trash lists the three new ones and the fixture's, the video ones with their kind and the file name as title.
	var tr struct {
		Items []struct {
			Path   string `json:"path"`
			Title  string `json:"title"`
			Kind   string `json:"kind"`
			Format string `json:"format"`
			Size   int64  `json:"size"`
		} `json:"items"`
	}
	_, b = e.do(t, "GET", "/api/v1/media/trash", "", nil)
	json.Unmarshal(b, &tr)
	got := map[string]string{}
	for _, it := range tr.Items {
		got[path.Base(it.Path)] = it.Kind + "/" + it.Format + "/" + it.Title
	}
	if len(tr.Items) != 4 || got["Film.mp4.trash"] != "video/MP4/Film.mp4" || got["Clip.MKV.trash"] != "video/MKV/Clip.MKV" || got["Alt.ts.trash"] != "recording//Alt" {
		t.Fatalf("trash list: %v (%s)", got, b)
	}

	// Restore is blocked while the original name is taken, and works after.
	box.FS.Put(mock.Root+"Film.mp4", "another video")
	if code, _, b := planOf("/api/v1/media/trash/restore/plan", `{"paths":["`+abs("Film.mp4.trash")+`"]}`); code != http.StatusConflict {
		t.Errorf("restore over a file of the same name: %d %s", code, b)
	}
	box.FS.Remove(mock.Root + "Film.mp4")
	code, id, b = planOf("/api/v1/media/trash/restore/plan", `{"paths":["`+abs("Film.mp4.trash")+`","`+abs("Sub/Clip.MKV.trash")+`"]}`)
	if code != http.StatusOK {
		t.Fatalf("restore plan: %d %s", code, b)
	}
	if resp, b := e.apply(t, id); resp.StatusCode != http.StatusOK {
		t.Fatalf("restore apply: %d %s", resp.StatusCode, b)
	}
	if !exists("Film.mp4") || !exists("Sub/Clip.MKV") || exists("Film.mp4.trash") || !exists("Film.ts") {
		t.Fatalf("after the restore: %v", box.FS.Paths())
	}

	// Emptying deletes the trashed video file only; a video of the same name that exists again stays.
	code, id, b = planOf("/api/v1/media/trash/plan", `{"paths":["`+abs("Film.mp4")+`"]}`)
	if code != http.StatusOK {
		t.Fatalf("trash again: %d %s", code, b)
	}
	e.apply(t, id)
	box.FS.Put(mock.Root+"Film.mp4", "a new video of the same name")
	code, id, b = planOf("/api/v1/media/trash/empty/plan", `{"paths":["`+abs("Film.mp4.trash")+`"]}`)
	if code != http.StatusOK || !strings.Contains(string(b), `"file.delete"`) || strings.Contains(string(b), "Film.ts") {
		t.Fatalf("empty plan must name only the trashed file: %d %s", code, b)
	}
	if resp, b := e.apply(t, id); resp.StatusCode != http.StatusOK {
		t.Fatalf("empty apply: %d %s", resp.StatusCode, b)
	}
	if exists("Film.mp4.trash") || !exists("Film.mp4") || !exists("Film.ts") || !exists("Film.ts.meta") || !exists("Film.jpg") {
		t.Fatalf("after emptying: %v", box.FS.Paths())
	}

	// Not a video of a supported format, a link-like or missing path: refused.
	box.FS.Put(mock.Root+"Frei.avi", "avi")
	for _, c := range []struct{ path, body string }{
		{"/api/v1/media/trash/plan", `{"paths":["` + abs("Frei.avi") + `"]}`},
		{"/api/v1/media/trash/plan", `{"paths":["` + abs("Nichts.mp4") + `"]}`},
		{"/api/v1/media/trash/restore/plan", `{"paths":["` + abs("Frei.avi") + `"]}`},
	} {
		if resp, b := e.do(t, "POST", c.path, c.body, nil); resp.StatusCode == http.StatusOK {
			t.Errorf("%s %s must be refused: %s", c.path, c.body, b)
		}
	}
	// A trashed name that is taken by a trashed file already: the trash plan is refused.
	box.FS.Put(mock.Root+"Doppelt.mp4", "a")
	box.FS.Put(mock.Root+"Doppelt.mp4.trash", "b")
	if resp, b := e.do(t, "POST", "/api/v1/media/trash/plan", `{"paths":["`+abs("Doppelt.mp4")+`"]}`, nil); resp.StatusCode != http.StatusConflict {
		t.Errorf("trash over a trashed file: %d %s", resp.StatusCode, b)
	}
}

// Renaming an ordinary video file (M3c): the extension stays, companions go
// along only when the file is their only owner, a title change is refused.
func TestMedia_RenameAnOrdinaryVideoFile(t *testing.T) {
	box := mock.New()
	for _, f := range []string{"Solo.mp4", "Solo.de.srt", "Solo.nfo", "Paar.mp4", "Paar.ts", "Paar.srt"} {
		box.FS.Put(mock.Root+f, "x")
	}
	box.FS.Put(mock.Root+"Paar.ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\nPaar\n\n1696532400\n")
	e := newEnvWith(t, box)
	exists := func(rel string) bool { _, err := box.FS.Lstat(mock.Root + rel); return err == nil }
	abs := func(rel string) string { return "/" + mock.Root + rel }
	rename := func(rel, name, extra string) (*http.Response, string, []byte) {
		t.Helper()
		resp, b := e.do(t, "POST", "/api/v1/media/rename/plan", `{"path":"`+abs(rel)+`","newName":"`+name+`"`+extra+`}`, nil)
		var out struct{ Plan struct{ ID string } }
		json.Unmarshal(b, &out)
		return resp, out.Plan.ID, b
	}

	resp, id, b := rename("Solo.mp4", "Neu.mp4", "")
	if resp.StatusCode != http.StatusOK || !exists("Solo.mp4") || strings.Contains(string(b), "companionsKept") {
		t.Fatalf("plan: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.apply(t, id); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	if !exists("Neu.mp4") || !exists("Neu.de.srt") || !exists("Neu.nfo") || exists("Solo.mp4") || exists("Solo.de.srt") {
		t.Fatalf("after: %v", box.FS.Paths())
	}

	// Shared stem: only the video is renamed, the preview says which files stay.
	resp, id, b = rename("Paar.mp4", "Anders", "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "media.companionsKept") || !strings.Contains(string(b), "Paar.srt") {
		t.Fatalf("shared stem plan: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.apply(t, id); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	if !exists("Anders.mp4") || !exists("Paar.ts") || !exists("Paar.ts.meta") || !exists("Paar.srt") || exists("Anders.srt") {
		t.Fatalf("after the shared-stem rename: %v", box.FS.Paths())
	}

	// A title belongs to a recording's .meta: refused; a name that is taken, the same name, a bad name.
	for _, c := range []struct{ rel, name, extra string }{
		{"Neu.mp4", "Titel", `,"title":"Ein Titel"`},
		{"Neu.mp4", "Anders", ""},
		{"Neu.mp4", "Neu", ""},
		{"Neu.mp4", "a/b", ""},
		{"Neu.mp4", ".versteckt", ""},
	} {
		if resp, _, b := rename(c.rel, c.name, c.extra); resp.StatusCode == http.StatusOK {
			t.Errorf("%+v must be refused: %s", c, b)
		}
	}
	// A recording still renames as before, the shared-stem video stays.
	resp, id, b = rename("Paar.ts", "Neuer Paar", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("recording rename: %d %s", resp.StatusCode, b)
	}
	e.apply(t, id)
	if !exists("Neuer Paar.ts") || !exists("Anders.mp4") {
		t.Errorf("after the recording rename: %v", box.FS.Paths())
	}
}

// What is inside a recording or a video file is read on demand, for one file
// (M3c); anything else is refused.
func TestMedia_InfoOfOneFile(t *testing.T) {
	box := mock.New()
	box.FS.Put(mock.Root+"Film.mp4", "video")
	box.FS.Put(mock.Root+"Film.ts.meta", "x")
	box.FS.Put(mock.Root+"Frei.avi", "avi")
	e := newEnvWith(t, box)
	get := func(p string) (int, []byte) {
		resp, b := e.do(t, "GET", "/api/v1/media/info?path="+url.QueryEscape(p), "", nil)
		return resp.StatusCode, b
	}
	var got struct {
		Path string `json:"path"`
		Info struct {
			Duration float64 `json:"duration"`
			Streams  []struct {
				Kind  string `json:"kind"`
				Codec string `json:"codec"`
			} `json:"streams"`
		} `json:"info"`
	}
	code, b := get("/" + mock.Root + "Film.mp4")
	json.Unmarshal(b, &got)
	if code != http.StatusOK || got.Info.Duration != 5400 || len(got.Info.Streams) != 4 || got.Info.Streams[0].Kind != "video" {
		t.Fatalf("info: %d %s", code, b)
	}
	// A recording works too. Without its .eit nothing is said about its length;
	// announced for 3 h and 90 minutes long (the mock's answer), it is short.
	var rec struct {
		Short     *bool `json:"short"`
		Scheduled int   `json:"scheduled"`
	}
	code, b = get("/" + bauerTS)
	json.Unmarshal(b, &rec)
	if code != http.StatusOK || rec.Short != nil {
		t.Errorf("recording without an .eit: %d %s", code, b)
	}
	box.FS.Put(strings.TrimSuffix(bauerTS, ".ts")+".eit", string([]byte{0x00, 0x01, 0xea, 0x29, 0x19, 0x15, 0x00, 0x03, 0x00, 0x00, 0x00}))
	rec.Short = nil
	code, b = get("/" + bauerTS)
	json.Unmarshal(b, &rec)
	if code != http.StatusOK || rec.Short == nil || !*rec.Short || rec.Scheduled != 3*3600 {
		t.Errorf("a recording far shorter than announced: %d %s", code, b)
	}
	// A video file has no announced programme.
	rec.Short = nil
	_, b = get("/" + mock.Root + "Film.mp4")
	json.Unmarshal(b, &rec)
	if rec.Short != nil {
		t.Errorf("a video file has no scheduled length: %s", b)
	}
	for _, p := range []string{"/" + mock.Root + "Frei.avi", "/" + mock.Root + "Film.ts.meta", "/" + mock.Root + "Nichts.mp4", "/etc/passwd", "/" + mock.Root + "../../etc/passwd"} {
		if code, b := get(p); code == http.StatusOK {
			t.Errorf("%s must be refused: %s", p, b)
		}
	}
}

// Codex review of M3: a plan that was right at the preview must not act on a
// changed folder; folder operations and the trash of a video follow the same
// busy rule as a recording.
func TestMedia_VideoFilesAndChangedFolders(t *testing.T) {
	box := mock.New()
	box.FS.Put(mock.Root+"Film.mp4", "video")
	box.FS.Put(mock.Root+"Film.srt", "sub")
	box.FS.Put(mock.Root+"Ordner/Clip.mkv", "mkv")
	e := newEnvWith(t, box)
	exists := func(rel string) bool { _, err := box.FS.Lstat(mock.Root + rel); return err == nil }
	abs := func(rel string) string { return "/" + mock.Root + rel }
	root := strings.TrimSuffix(mock.Root, "/")
	post := func(path, body string) (int, string, []byte) {
		resp, b := e.do(t, "POST", path, body, nil)
		var out struct{ Plan struct{ ID string } }
		json.Unmarshal(b, &out)
		return resp.StatusCode, out.Plan.ID, b
	}

	// The subtitle goes with the video at the preview; a second video of the same
	// name appears before the confirm: the plan is stale, nothing is renamed.
	code, id, b := post("/api/v1/media/rename/plan", `{"path":"`+abs("Film.mp4")+`","newName":"Neu"}`)
	if code != http.StatusOK || !strings.Contains(string(b), "Film.srt") {
		t.Fatalf("plan: %d %s", code, b)
	}
	box.FS.Put(mock.Root+"Film.mkv", "another video")
	if resp, _ := e.apply(t, id); resp.StatusCode == http.StatusOK {
		t.Error("a possible second owner since the preview must make the plan stale")
	}
	if !exists("Film.mp4") || !exists("Film.srt") || exists("Neu.mp4") {
		t.Errorf("nothing may have changed: %v", box.FS.Paths())
	}

	// A video that is playing blocks its trash, and the rename and the deletion of its folder.
	box.Playing = "4097:0:1:0:0:0:0:0:0:0:" + abs("Ordner/Clip.mkv")
	if code, _, b := post("/api/v1/media/trash/plan", `{"paths":["`+abs("Ordner/Clip.mkv")+`"]}`); code != http.StatusConflict {
		t.Errorf("trash of a playing video: %d %s", code, b)
	}
	if code, _, b := post("/api/v1/media/folders/rename/plan", `{"dir":"`+root+`/Ordner","newName":"Anders"}`); code != http.StatusConflict {
		t.Errorf("rename of a folder with a playing video: %d %s", code, b)
	}
	if code, _, b := post("/api/v1/media/folders/delete/plan", `{"dirs":["`+root+`/Ordner"]}`); code != http.StatusConflict {
		t.Errorf("delete of a folder with a playing video: %d %s", code, b)
	}
}

// The assistant and global search treat an ordinary video file explicitly: no
// trash plan for the assistant, no "watch" action in search (Codex review of M3).
func TestMedia_VideoFilesInTheAssistantAndSearch(t *testing.T) {
	box := mock.New()
	box.FS.Put(mock.Root+"Urlaubsfilm Mallorca.mp4", "video")
	e := newEnvWith(t, box)
	admin, _, _ := e.household(t)
	_, b := e.do(t, "POST", "/api/v1/tokens", `{"name":"helper","kind":"mcp"}`, withProfile(admin))
	secret := tokenFrom(t, b)
	resp, body := e.do(t, "POST", "/api/v1/proposals", `{"capability":"recordings.trash","reason":"x","input":{"paths":["/`+mock.Root+`Urlaubsfilm Mallorca.mp4"]}}`, bearer(secret))
	if resp.StatusCode == http.StatusCreated {
		t.Errorf("the assistant must not plan the trash of a video file: %s", body)
	}
	// Search finds it and opens its folder, without a watch action.
	_, raw := e.do(t, "GET", "/api/v1/search?q=Mallorca", "", withProfile(admin))
	var res struct {
		Results []struct {
			Title   string `json:"title"`
			Path    string `json:"path"`
			Actions []struct {
				ID string `json:"id"`
			} `json:"actions"`
		} `json:"results"`
	}
	json.Unmarshal(raw, &res)
	found := false
	for _, r := range res.Results {
		if strings.Contains(r.Title, "Mallorca") {
			found = true
			if len(r.Actions) != 0 {
				t.Errorf("a video file must have no watch action: %+v", r)
			}
		}
	}
	if !found {
		t.Errorf("search did not find the video file: %s", raw)
	}
}

// The naming scheme for a video file reads only the file's own name (M3c).
func TestMedia_SuggestANameForAVideoFile(t *testing.T) {
	box := mock.New()
	for _, f := range []string{"Heat (1995).mp4", "Heat.mkv", "Die Show - S01E02 - Pilot.mkv", "Show.S02E05.mkv", "1917.mp4", "Alles klar (Teil 2).mp4", "Heat (1995) HD.MP4"} {
		box.FS.Put(mock.Root+f, "x")
	}
	box.FS.Put(mock.Root+"Film (2001).mp4", "x")
	box.FS.Put(mock.Root+"Film (2001).mp4.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\nAnderer Titel\n\n1696532400\n")
	e := newEnvWith(t, box)
	suggest := func(file, source string) []struct {
		Name   string `json:"name"`
		Source string `json:"source"`
	} {
		t.Helper()
		resp, b := e.do(t, "POST", "/api/v1/media/rename/suggest", `{"path":"/`+mock.Root+file+`","source":"`+source+`"}`, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s", file, resp.StatusCode, b)
		}
		var out struct {
			Suggestions []struct {
				Name   string `json:"name"`
				Source string `json:"source"`
			} `json:"suggestions"`
		}
		json.Unmarshal(b, &out)
		return out.Suggestions
	}
	// What the scheme writes for each name: nothing when it already fits or nothing can be read.
	for _, file := range []string{
		"Die Show - S01E02 - Pilot.mkv", // already named by the scheme
		"Heat (1995).mp4",               // already fits
		"Heat.mkv",                      // a title only: unchanged
		"1917.mp4",                      // a bare number is a title, not a year
		"Film (2001).mp4",               // the video's .meta is not read
		"Heat (1995) HD.MP4",            // a year that is not at the end stays in the title
	} {
		if got := suggest(file, "metadata"); len(got) != 0 {
			t.Errorf("%s: %+v", file, got)
		}
	}
	// The release style: the dots are spaces, the episode token is read.
	for file, want := range map[string]string{"Show.S02E05.mkv": "Show - S02E05", "Die.Show.S01E02.mkv": "Die Show - S01E02", "Der_Film_(2019).mp4": "Der Film (2019)"} {
		box.FS.Put(mock.Root+file, "x")
		got := suggest(file, "metadata")
		if len(got) != 1 || got[0].Name != want || got[0].Source != "filename" {
			t.Errorf("%s: %+v, want %q", file, got, want)
		}
	}
	// A name too long for the limit would lose its episode token: nothing is suggested.
	long := strings.Repeat("界", 80) + ".S01E02.mp4"
	box.FS.Put(mock.Root+long, "x")
	if got := suggest(long, "metadata"); len(got) != 0 {
		t.Errorf("a cut name that lost its episode: %+v", got)
	}
	// The other sources have nothing to say about a video file for now.
	for _, src := range []string{"tmdb", "ai"} {
		if got := suggest("Heat.mkv", src); len(got) != 0 {
			t.Errorf("%s: %+v", src, got)
		}
	}
}

// Codex review round 4.
func TestMedia_Round4(t *testing.T) {
	box := mock.New()
	box.FS.Put(mock.Root+"Film.ts.trash", "t")
	box.FS.Put(mock.Root+"Film.ts.meta", "x")
	box.FS.Put(mock.Root+"Film.jpg", "j")
	box.FS.Put(mock.Root+"Ordner/a.ts", "a")
	e := newEnvWith(t, box)
	exists := func(rel string) bool { _, err := box.FS.Lstat(mock.Root + rel); return err == nil }
	abs := func(rel string) string { return "/" + mock.Root + rel }
	root := strings.TrimSuffix(mock.Root, "/")
	post := func(path, body string) (int, string) {
		resp, b := e.do(t, "POST", path, body, nil)
		var out struct{ Plan struct{ ID string } }
		json.Unmarshal(b, &out)
		return resp.StatusCode, out.Plan.ID
	}

	// Emptying the trash: the artwork gains another owner (a video of the same name) after the preview.
	code, id := post("/api/v1/media/trash/empty/plan", `{"paths":["`+abs("Film.ts.trash")+`"]}`)
	if code != http.StatusOK {
		t.Fatalf("empty plan: %d", code)
	}
	box.FS.Put(mock.Root+"Film.mp4", "v")
	if resp, _ := e.apply(t, id); resp.StatusCode == http.StatusOK {
		t.Error("emptying must be stale when the artwork has another owner now")
	}
	if !exists("Film.jpg") || !exists("Film.ts.trash") {
		t.Errorf("nothing may have been deleted: %v", box.FS.Paths())
	}

	// Deleting a folder: a file that arrives after the preview is not deleted unseen.
	code, id = post("/api/v1/media/folders/delete/plan", `{"dirs":["`+root+`/Ordner"]}`)
	if code != http.StatusOK {
		t.Fatalf("delete plan: %d", code)
	}
	box.FS.Put(mock.Root+"Ordner/New.mkv", "arrived")
	if resp, _ := e.apply(t, id); resp.StatusCode == http.StatusOK {
		t.Error("a file that arrived since the preview must make the deletion stale")
	}
	if !exists("Ordner/New.mkv") || !exists("Ordner/a.ts") {
		t.Errorf("nothing may have been deleted: %v", box.FS.Paths())
	}

	// File info is for people who manage recordings.
	_, viewer, _ := e.household(t)
	if resp, b := e.do(t, "GET", "/api/v1/media/info?path="+url.QueryEscape(abs("Ordner/a.ts")), "", withProfile(viewer)); resp.StatusCode != http.StatusForbidden {
		t.Errorf("a viewer reads file info: %d %s", resp.StatusCode, b)
	}
}

// Codex review round 5: deleting a folder is checked against the whole preview,
// the undo ignores the box rewriting a cut list, suggestions near the length limit
// are dropped whatever the scheme is.
func TestMedia_Round5(t *testing.T) {
	box := mock.New()
	box.FS.Put(mock.Root+"A/a.mp4", "video")
	box.FS.Put(mock.Root+"B/b.mp4", "video")
	box.FS.Put(mock.Root+"Rec.ts", "recording")
	box.FS.Put(mock.Root+"Rec.ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\nRec\n\n1696532400\n")
	e := newEnvWith(t, box)
	exists := func(rel string) bool { _, err := box.FS.Lstat(mock.Root + rel); return err == nil }
	abs := func(rel string) string { return "/" + mock.Root + rel }
	root := strings.TrimSuffix(mock.Root, "/")
	post := func(path, body string) (int, string) {
		resp, b := e.do(t, "POST", path, body, nil)
		var out struct{ Plan struct{ ID string } }
		json.Unmarshal(b, &out)
		return resp.StatusCode, out.Plan.ID
	}

	// Two folders to delete; an empty sub-folder arrives in the second after the preview:
	// nothing at all is deleted, the first folder included.
	code, id := post("/api/v1/media/folders/delete/plan", `{"dirs":["`+root+`/A","`+root+`/B"]}`)
	if code != http.StatusOK {
		t.Fatalf("delete plan: %d", code)
	}
	box.FS.Mkdir(mock.Root + "B/Neu")
	if resp, _ := e.apply(t, id); resp.StatusCode == http.StatusOK {
		t.Error("a folder that arrived since the preview must make the deletion stale")
	}
	if !exists("A/a.mp4") || !exists("B/b.mp4") {
		t.Errorf("nothing may be deleted: %v", box.FS.Paths())
	}

	// A batch move of the recording can be undone although the box wrote a cut list meanwhile.
	code, id = post("/api/v1/media/move/plan", `{"paths":["`+abs("Rec.ts")+`"],"dir":"`+root+`/Neu"}`)
	if code != http.StatusOK {
		t.Fatalf("move plan: %d", code)
	}
	if resp, b := e.apply(t, id); resp.StatusCode != http.StatusOK {
		t.Fatalf("move: %d %s", resp.StatusCode, b)
	}
	var undo struct{ Batch struct{ ID int64 } }
	_, b := e.do(t, "GET", "/api/v1/media/rename/undo", "", nil)
	json.Unmarshal(b, &undo)
	code, id = post("/api/v1/media/rename/undo/plan", fmt.Sprintf(`{"id":%d}`, undo.Batch.ID))
	if code != http.StatusOK {
		t.Fatalf("undo plan: %d", code)
	}
	box.FS.Put(mock.Root+"Neu/Rec.ts.cuts", "written while it was watched") // playback made a cut list
	if resp, b := e.apply(t, id); resp.StatusCode != http.StatusOK {
		t.Errorf("the undo must not go stale for a cut list: %d %s", resp.StatusCode, b)
	}
}

// A file system that can be made to swap a folder for a link, or to change a file
// while the deletion runs (Codex round 6).
type tamperFS struct {
	*recfs.Mem
	mu          sync.Mutex   // the warm-up index reads linkAt while a test sets it
	linkAt      string       // Lstat of this path answers "a link"
	afterRemove func(string) // called after each Remove
}

func (t *tamperFS) setLinkAt(p string) { t.mu.Lock(); t.linkAt = p; t.mu.Unlock() }

type linkInfo struct{ fs.FileInfo }

func (linkInfo) Mode() fs.FileMode { return fs.ModeSymlink | 0o777 }
func (linkInfo) IsDir() bool       { return false }

func (t *tamperFS) Lstat(name string) (fs.FileInfo, error) {
	fi, err := t.Mem.Lstat(name)
	t.mu.Lock()
	linkAt := t.linkAt
	t.mu.Unlock()
	if err == nil && linkAt != "" && strings.TrimSuffix(name, "/") == linkAt {
		return linkInfo{fi}, nil
	}
	return fi, err
}

func (t *tamperFS) Remove(name string) error {
	err := t.Mem.Remove(name)
	if t.afterRemove != nil {
		t.afterRemove(name)
	}
	return err
}

func TestMedia_FolderDeleteRound6(t *testing.T) {
	box := mock.New()
	box.FS.Put(mock.Root+"A/a.mp4", "video")
	box.FS.Put(mock.Root+"B/b.mp4", "video")
	fsys := &tamperFS{Mem: box.FS}
	e := newEnvWithOptions(t, box, atmock.New(), fsys)
	exists := func(rel string) bool { _, err := box.FS.Lstat(mock.Root + rel); return err == nil }
	root := strings.TrimSuffix(mock.Root, "/")
	plan := func(dirs string) string {
		resp, b := e.do(t, "POST", "/api/v1/media/folders/delete/plan", `{"dirs":`+dirs+`}`, nil)
		var out struct{ Plan struct{ ID string } }
		json.Unmarshal(b, &out)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("plan: %d %s", resp.StatusCode, b)
		}
		return out.Plan.ID
	}

	// The folder became a link after the preview: nothing is deleted.
	id := plan(`["` + root + `/A"]`)
	fsys.setLinkAt(root + "/A")
	if resp, _ := e.apply(t, id); resp.StatusCode == http.StatusOK {
		t.Error("a folder that became a link must make the deletion stale")
	}
	fsys.setLinkAt("")
	if !exists("A/a.mp4") {
		t.Fatal("nothing may be deleted through a link")
	}

	// A file of the second folder is replaced while the first one is being deleted: the
	// replacement is not deleted, and the answer says which folders are gone.
	id = plan(`["` + root + `/A","` + root + `/B"]`)
	fsys.afterRemove = func(name string) {
		if strings.HasSuffix(name, "A/a.mp4") {
			box.FS.Put(mock.Root+"B/b.mp4", "a different and longer video")
		}
	}
	resp, b := e.apply(t, id)
	if resp.StatusCode == http.StatusOK || !strings.Contains(string(b), "media_folder_delete_partial") || !strings.Contains(string(b), root+"/A") {
		t.Errorf("a partial deletion must be reported with what is gone: %d %s", resp.StatusCode, b)
	}
	if exists("A/a.mp4") || !exists("B/b.mp4") {
		t.Errorf("A is gone, the replaced file in B stays: %v", box.FS.Paths())
	}
}

// A video file that changed since the move is not put back over the change.
func TestMedia_UndoOfAVideoMoveNoticesAChangedFile(t *testing.T) {
	box := mock.New()
	box.FS.Put(mock.Root+"Film.mp4", "video")
	e := newEnvWith(t, box)
	root := strings.TrimSuffix(mock.Root, "/")
	q, _ := json.Marshal(map[string]any{"paths": []string{"/" + mock.Root + "Film.mp4"}, "dir": root + "/Neu"})
	_, b := e.do(t, "POST", "/api/v1/media/move/plan", string(q), nil)
	var out struct{ Plan struct{ ID string } }
	json.Unmarshal(b, &out)
	if resp, b := e.apply(t, out.Plan.ID); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}
	box.FS.Put(mock.Root+"Neu/Film.mp4", "a different, longer file")
	var undo struct{ Batch struct{ ID int64 } }
	_, b = e.do(t, "GET", "/api/v1/media/rename/undo", "", nil)
	json.Unmarshal(b, &undo)
	resp, b := e.do(t, "POST", "/api/v1/media/rename/undo/plan", fmt.Sprintf(`{"id":%d}`, undo.Batch.ID), nil)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("a changed file must stop the undo: %d %s", resp.StatusCode, b)
	}
}

func TestMedia_FoldersCreateRenameDelete(t *testing.T) {
	box := mock.New()
	put := func(rel string) {
		box.FS.Put(mock.Root+rel+".ts", "recording")
		box.FS.Put(mock.Root+rel+".ts.meta", "1:0:19:2EE3:441:1:C00000:0:0:0:\nT\n\n1696532400\n")
	}
	put("Serien/Bones/20231005 2015 - RTL - Bones")
	put("Serien/Bones/Staffel 1/20231012 2015 - RTL - Bones")
	put("Serien/Lost/20231101 2015 - RTL - Lost")
	e := newEnvWith(t, box)
	root := strings.TrimSuffix(mock.Root, "/")
	exists := func(rel string) bool { _, err := box.FS.Lstat(mock.Root + rel); return err == nil }
	post := func(path, body string) (int, []byte, string) {
		resp, b := e.do(t, "POST", path, body, nil)
		var out struct{ Plan struct{ ID string } }
		json.Unmarshal(b, &out)
		return resp.StatusCode, b, out.Plan.ID
	}

	// Make an empty folder (visible, although nothing is in it).
	if code, b, _ := post("/api/v1/media/folders/create/plan", fmt.Sprintf(`{"parent":%q,"name":"a/b"}`, root+"/Serien")); code != http.StatusBadRequest {
		t.Errorf("a name with a slash: %d %s", code, b)
	}
	if code, b, _ := post("/api/v1/media/folders/create/plan", fmt.Sprintf(`{"parent":%q,"name":"Bones"}`, root+"/Serien")); code != http.StatusConflict {
		t.Errorf("an existing folder: %d %s", code, b)
	}
	if code, b, _ := post("/api/v1/media/folders/create/plan", `{"parent":"/etc","name":"x"}`); code != http.StatusBadRequest {
		t.Errorf("outside the recording folders: %d %s", code, b)
	}
	code, b, id := post("/api/v1/media/folders/create/plan", fmt.Sprintf(`{"parent":%q,"name":"Leer"}`, root+"/Serien"))
	if code != http.StatusOK || exists("Serien/Leer") {
		t.Fatalf("create plan: %d %s (the preview must not make it)", code, b)
	}
	if resp, b := e.apply(t, id); resp.StatusCode != http.StatusOK || !exists("Serien/Leer") {
		t.Fatalf("create apply: %d %s", resp.StatusCode, b)
	}
	if f := e.folder(t, root+"/Serien"); len(f.Subfolders) != 3 {
		t.Errorf("the empty folder must be listed: %+v", f.Subfolders)
	}

	// Rename: everything comes along; a recording folder itself cannot be renamed.
	if code, b, _ := post("/api/v1/media/folders/rename/plan", fmt.Sprintf(`{"dir":%q,"newName":"X"}`, root)); code != http.StatusBadRequest {
		t.Errorf("a recording folder: %d %s", code, b)
	}
	if code, b, _ := post("/api/v1/media/folders/rename/plan", fmt.Sprintf(`{"dir":%q,"newName":"Lost"}`, root+"/Serien/Bones")); code != http.StatusConflict {
		t.Errorf("name taken: %d %s", code, b)
	}
	code, b, id = post("/api/v1/media/folders/rename/plan", fmt.Sprintf(`{"dir":%q,"newName":"Knochen"}`, root+"/Serien/Bones"))
	if code != http.StatusOK || !strings.Contains(string(b), `"recordings":2`) {
		t.Fatalf("rename plan: %d %s", code, b)
	}
	if resp, b := e.apply(t, id); resp.StatusCode != http.StatusOK {
		t.Fatalf("rename apply: %d %s", resp.StatusCode, b)
	}
	if !exists("Serien/Knochen/Staffel 1/20231012 2015 - RTL - Bones.ts.meta") || exists("Serien/Bones/20231005 2015 - RTL - Bones.ts") {
		t.Errorf("after the rename: %v", box.FS.Paths())
	}

	// Delete: the preview names what goes; a folder inside another selected one goes with it.
	code, b, id = post("/api/v1/media/folders/delete/plan", fmt.Sprintf(`{"dirs":[%q,%q,%q]}`, root+"/Serien/Knochen", root+"/Serien/Knochen/Staffel 1", root+"/Serien/Leer"))
	var del struct {
		Folders []struct {
			Name           string   `json:"name"`
			Recordings     []string `json:"recordings"`
			RecordingCount int      `json:"recordingCount"`
			Files          int      `json:"files"`
			Folders        int      `json:"folders"`
		} `json:"folders"`
	}
	json.Unmarshal(b, &del)
	if code != http.StatusOK || len(del.Folders) != 2 || del.Folders[0].Name != "Knochen" || del.Folders[0].RecordingCount != 2 || del.Folders[0].Files != 4 || del.Folders[0].Folders != 1 || len(del.Folders[0].Recordings) != 2 {
		t.Fatalf("delete preview: %d %s", code, b)
	}
	if !exists("Serien/Knochen/Staffel 1/20231012 2015 - RTL - Bones.ts") {
		t.Fatal("the preview must delete nothing")
	}
	// A file added since the preview makes the plan stale.
	box.FS.Put(mock.Root+"Serien/Knochen/neu.txt", "x")
	if resp, b := e.apply(t, id); resp.StatusCode == http.StatusOK {
		t.Fatalf("a changed folder must make the plan stale: %s", b)
	}
	_, b, id = post("/api/v1/media/folders/delete/plan", fmt.Sprintf(`{"dirs":[%q,%q]}`, root+"/Serien/Knochen", root+"/Serien/Leer"))
	if resp, b2 := e.apply(t, id); resp.StatusCode != http.StatusOK {
		t.Fatalf("delete apply: %d %s %s", resp.StatusCode, b2, b)
	}
	if exists("Serien/Knochen") || exists("Serien/Leer") || !exists("Serien/Lost/20231101 2015 - RTL - Lost.ts") {
		t.Errorf("after the delete: %v", box.FS.Paths())
	}
	if code, b, _ := post("/api/v1/media/folders/delete/plan", fmt.Sprintf(`{"dirs":[%q]}`, root)); code != http.StatusBadRequest {
		t.Errorf("a recording folder cannot be deleted: %d %s", code, b)
	}
}

func TestMedia_EmptyTrashRechecksTheLiveTwinAtApply(t *testing.T) {
	m := mock.New()
	e := newEnvWith(t, m)
	base := mock.Root + "Tatort/Repeat"
	trash := base + ".ts.trash"
	m.FS.Put(trash, "old recording")
	m.FS.Put(base+".ts.meta", "old title")
	var p planResp
	e.json(t, "POST", "/api/v1/media/trash/empty/plan", fmt.Sprintf(`{"paths":[%q]}`, trash), nil, 200, &p)
	m.FS.Put(base+".ts", "new recording")
	m.FS.Put(base+".ts.meta", "new title") // same size as the previewed sidecar
	resp, _ := e.apply(t, p.Plan.ID)
	if resp.StatusCode != http.StatusConflict || content(m, trash) != "old recording" ||
		content(m, base+".ts.meta") != "new title" || content(m, base+".ts") != "new recording" {
		t.Fatalf("apply %d, trash %q, live metadata %q, live recording %q", resp.StatusCode,
			content(m, trash), content(m, base+".ts.meta"), content(m, base+".ts"))
	}
}
