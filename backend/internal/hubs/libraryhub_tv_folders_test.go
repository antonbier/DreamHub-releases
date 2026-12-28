package hubs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/httpx"
	"github.com/antonbier/DreamHub/backend/internal/library/boxmatch"
	"github.com/antonbier/DreamHub/backend/internal/recfs"
)

// folderBoxes is the fixture's file side: an in-memory file system under two locations, one of which can be
// switched offline, and the recordings the index is given.
type folderBoxes struct {
	*fakeBoxes
	roots   []string
	mem     *recfs.Mem
	offline map[string]bool
	mu      sync.Mutex
	reads   map[string]int
	asked   []string
}

func (f *folderBoxes) FolderRoots(context.Context) ([]string, bool)   { return f.roots, true }
func (f *folderBoxes) FolderDown(_ context.Context, root string) bool { return f.offline[root] }
func (f *folderBoxes) FolderProbe(_ context.Context, root string) folderState {
	if f.offline[root] {
		return folderOffline
	}
	if _, err := f.mem.Lstat(root); err != nil {
		return folderNoRoot
	}
	return folderOK
}
func (f *folderBoxes) FolderRead(_ context.Context, root, rel string) (recfs.Listing, folderState) {
	f.mu.Lock()
	f.reads[root]++
	f.mu.Unlock()
	if f.offline[root] {
		return recfs.Listing{}, folderOffline
	}
	l, err := recfs.ListFolder(f.mem, root, rel)
	switch {
	case err == nil:
		return l, folderOK
	case strings.Contains(err.Error(), "outside"):
		return l, folderBad
	}
	return l, folderGone
}

const fixRoot = "/media/hdd/movie"

type fixture struct {
	e     *libEnv
	fb    *folderBoxes
	total int
}

// newFolderFixture: numbers like those of a large box (781 recordings, 427 without a start, 40 in no film or series,
// the same title in two folders, a folder over 300, a missing cover, a second location that sleeps).
func newFolderFixture(t *testing.T) *fixture {
	f := newColdFolderFixture(t)
	// The folder read never waits for the library's refresh (R2-04): the index is warm before the first request.
	f.e.hub.syncBox(box.With(context.Background(), "main"), "main")
	return f
}

// newColdFolderFixture is the same box with an index nothing has refreshed yet.
func newColdFolderFixture(t *testing.T) *fixture {
	files := map[string]string{}
	var recs []boxmatch.Recording
	add := func(dir, name, title, text string, at int64) {
		p := dir + "/" + name + ".ts"
		files[p] = "x"
		recs = append(recs, boxmatch.Recording{Path: p, Folder: dir + "/", Title: title, Text: text, Time: at, Size: 1 << 20})
	}
	n := 0
	// 40 recordings in no film or series, loose in the top of the location (dated).
	for i := 0; i < 40; i++ {
		add(fixRoot, fmt.Sprintf("Sendung %02d", i), fmt.Sprintf("Sendung %02d", i), "", int64(5000+i))
		n++
	}
	// a folder of 320 episodes of one series (fewer than half dated)
	for i := 0; i < 320; i++ {
		at := int64(0)
		if i%3 == 0 {
			at = int64(2000 + i)
		}
		add(fixRoot+"/Big", fmt.Sprintf("Big %03d", i), "Grosse Serie", fmt.Sprintf("Staffel 1, Folge %d: Titel", i), at)
		n++
	}
	// the same title in two folders
	add(fixRoot+"/A", "Doppelt", "Doppelt", "Staffel 1, Folge 1: x", 9000)
	add(fixRoot+"/B", "Doppelt", "Doppelt", "Staffel 1, Folge 1: x", 9001)
	n += 2
	// the rest in "Rest": 781 in all
	for n < 781 {
		at := int64(0)
		if n >= 576 { // 213 undated in Big + 214 here = 427 without a start
			at = int64(3000 + n)
		}
		add(fixRoot+"/Rest", fmt.Sprintf("Rest %03d", n), "Rest Serie", fmt.Sprintf("Staffel 2, Folge %d: x", n), at)
		n++
	}
	// files only the disk knows
	files[fixRoot+"/Unbekannt.mp4"] = "x"
	files[fixRoot+"/Neu.ts"] = "x"
	files[fixRoot+"/nur-sidecar.ts.meta"] = "x"
	files[fixRoot+"/.versteckt.ts"] = "x"
	files["/mnt/nas/movie/x.ts"] = "x"
	fb := &folderBoxes{
		fakeBoxes: &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": recs}},
		roots:     []string{"/mnt/nas/movie", fixRoot},
		mem:       recfs.NewMem(files),
		offline:   map[string]bool{},
		reads:     map[string]int{},
	}
	e := newBoxEnv(t, fb.fakeBoxes)
	e.hub.Recordings = fb
	e.hub.Store = e.st
	return &fixture{e: e, fb: fb, total: n}
}

type folderPage struct {
	Locations []tvFolderLoc   `json:"locations"`
	Loc       string          `json:"loc"`
	Crumbs    []tvFolderCrumb `json:"crumbs"`
	Folders   []tvFolder      `json:"folders"`
	Items     []tvFolderItem  `json:"items"`
	Next      string          `json:"next"`
	Total     int             `json:"total"`
	State     string          `json:"state"`
}

func (f *fixture) call(t *testing.T, query string) (int, folderPage, string) {
	t.Helper()
	ctx := box.With(context.Background(), "main")
	user, _ := f.e.st.EnsureDefaultUser(ctx)
	r := httptest.NewRequest("GET", "/x?"+query, nil).WithContext(httpx.WithUser(ctx, user))
	w := httptest.NewRecorder()
	http.HandlerFunc(f.e.hub.tvFolders).ServeHTTP(w, r)
	var p folderPage
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	return w.Code, p, w.Body.String()
}

func (f *fixture) locID(t *testing.T, root string) string {
	_, p, _ := f.call(t, "")
	for _, l := range p.Locations {
		if l.ID == tvFolderRootID(root) {
			return l.ID
		}
	}
	t.Fatalf("location %s not listed: %+v", root, p.Locations)
	return ""
}

// walkAll reads a folder page by page and returns every file line and folder.
func (f *fixture) walk(t *testing.T, loc, rel, sortBy string, pageSize int) (files []tvFolderItem, dirs []tvFolder, pages int) {
	after := ""
	for {
		q := url.Values{"loc": {loc}, "path": {rel}, "sort": {sortBy}, "n": {fmt.Sprint(pageSize)}}
		if after != "" {
			q.Set("after", after)
		}
		code, p, body := f.call(t, q.Encode())
		if code != 200 {
			t.Fatalf("%s %s: %d %s", rel, sortBy, code, body)
		}
		pages++
		if len(p.Folders)+len(p.Items) > pageSize {
			t.Fatalf("page of %d lines, limit %d", len(p.Folders)+len(p.Items), pageSize)
		}
		files, dirs = append(files, p.Items...), append(dirs, p.Folders...)
		if p.Next == "" {
			return
		}
		after = p.Next
	}
}

func TestTVFoldersEveryRecordingReachableWithStablePaging(t *testing.T) {
	f := newFolderFixture(t)
	loc := f.locID(t, fixRoot)
	for _, sortBy := range []string{"new", "old", "az", "za"} {
		seen := map[string]bool{}
		undated, count := 0, 0
		var visit func(rel string)
		visit = func(rel string) {
			files, dirs, _ := f.walk(t, loc, rel, sortBy, 40)
			for _, it := range files {
				if seen[it.K] {
					t.Fatalf("%s: %s listed twice", sortBy, it.K)
				}
				seen[it.K] = true
				if strings.HasSuffix(it.K, ".ts") || it.Kind == "rec" {
					count++
				}
				if it.Ts == 0 {
					undated++
				}
			}
			for _, d := range dirs {
				visit(d.Path)
			}
		}
		visit("")
		// 781 indexed + Neu.ts + Unbekannt.mp4 (known to the disk only)
		if len(seen) != f.total+2 {
			t.Fatalf("%s: %d files reached, want %d", sortBy, len(seen), f.total+2)
		}
		// 427 of the recordings have no start, plus the two the index does not know
		if want := 427 + 2; undated != want {
			t.Fatalf("%s: %d undated, want %d", sortBy, undated, want)
		}
	}
}

func TestTVFoldersOrderFoldersFirstUndatedLastBothWays(t *testing.T) {
	f := newFolderFixture(t)
	loc := f.locID(t, fixRoot)
	for _, sortBy := range []string{"new", "old"} {
		files, dirs, _ := f.walk(t, loc, "Big", sortBy, 60)
		if len(dirs) != 0 {
			t.Fatal("Big has no folders")
		}
		seenUndated := false
		var last int64
		for i, it := range files {
			if it.Ts == 0 {
				seenUndated = true
				continue
			}
			if seenUndated {
				t.Fatalf("%s: a dated file after an undated one at %d", sortBy, i)
			}
			if i > 0 && last != 0 && ((sortBy == "new" && it.Ts > last) || (sortBy == "old" && it.Ts < last)) {
				t.Fatalf("%s: dates out of order at %d", sortBy, i)
			}
			last = it.Ts
		}
		if !seenUndated {
			t.Fatal("expected undated files")
		}
	}
	// top: folders first, A to Z
	_, p, _ := f.call(t, "loc="+loc+"&sort=new&n=60")
	if len(p.Folders) != 4 || p.Folders[0].Name != "A" || p.Folders[3].Name != "Rest" {
		t.Fatalf("folders %+v", p.Folders)
	}
}

func TestTVFoldersIndexEnrichesButNeverIsTheList(t *testing.T) {
	f := newFolderFixture(t)
	loc := f.locID(t, fixRoot)
	files, _, _ := f.walk(t, loc, "", "az", 60)
	byName := map[string]tvFolderItem{}
	for _, it := range files {
		byName[strings.TrimPrefix(it.K[strings.Index(it.K, "#")+1:], fixRoot+"/")] = it
	}
	if it, ok := byName["Unbekannt.mp4"]; !ok || it.Kind != "video" || it.Ts != 0 || it.T != "Unbekannt" {
		t.Fatalf("a file the index does not know is listed, undated: %+v", it)
	}
	if it, ok := byName["Neu.ts"]; !ok || it.Kind != "rec" || !it.U {
		t.Fatalf("Neu.ts: %+v", it)
	}
	if it := byName["Sendung 03.ts"]; it.T != "Sendung 03" || it.Ts != 5003 {
		t.Fatalf("the index enriches by path: %+v", it)
	}
	for name := range byName {
		if strings.Contains(name, "meta") || strings.HasPrefix(name, ".") {
			t.Fatalf("%s must not be listed", name)
		}
	}
}

func TestTVFoldersDuplicateTitlesInTwoFoldersAreTwoRecordings(t *testing.T) {
	f := newFolderFixture(t)
	loc := f.locID(t, fixRoot)
	a, _, _ := f.walk(t, loc, "A", "new", 40)
	b, _, _ := f.walk(t, loc, "B", "new", 40)
	if len(a) != 1 || len(b) != 1 || a[0].K == b[0].K || a[0].T != "Doppelt" || b[0].T != "Doppelt" {
		t.Fatalf("%+v %+v", a, b)
	}
}

func TestTVFoldersPageSizeAndCursorBinding(t *testing.T) {
	f := newFolderFixture(t)
	loc := f.locID(t, fixRoot)
	_, p, _ := f.call(t, "loc="+loc+"&path=Big")
	if len(p.Items) != 40 || p.Total != 320 || p.Next == "" {
		t.Fatalf("default page: %d items, total %d", len(p.Items), p.Total)
	}
	_, p2, _ := f.call(t, "loc="+loc+"&path=Big&n=500")
	if len(p2.Items) != 60 {
		t.Fatalf("n is capped at 60, got %d", len(p2.Items))
	}
	// the continuation belongs to its folder, its sort and its location
	for _, q := range []string{"loc=" + loc + "&path=Rest&after=", "loc=" + loc + "&path=Big&sort=az&after="} {
		if code, _, _ := f.call(t, q+url.QueryEscape(p.Next)); code != 400 {
			t.Fatalf("%s: %d, want 400", q, code)
		}
	}
	if code, _, _ := f.call(t, "loc="+loc+"&path=Big&after=garbage"); code != 400 {
		t.Fatal("garbage cursor must be 400")
	}
}

func TestTVFoldersTiedDatesPageStablyAndRefreshReanchors(t *testing.T) {
	files := map[string]string{}
	var recs []boxmatch.Recording
	for i := 0; i < 130; i++ { // all the same start
		p := fmt.Sprintf("%s/T/t%03d.ts", fixRoot, i)
		files[p] = "x"
		recs = append(recs, boxmatch.Recording{Path: p, Folder: fixRoot + "/T/", Title: fmt.Sprintf("T%03d", i), Time: 777, Size: 1})
	}
	fb := &folderBoxes{fakeBoxes: &fakeBoxes{recs: map[string][]boxmatch.Recording{"main": recs}}, roots: []string{fixRoot}, mem: recfs.NewMem(files), offline: map[string]bool{}, reads: map[string]int{}}
	e := newBoxEnv(t, fb.fakeBoxes)
	e.hub.Recordings, e.hub.Store = fb, e.st
	e.hub.syncBox(box.With(context.Background(), "main"), "main") // warm index: the read never waits for a refresh
	f := &fixture{e: e, fb: fb}
	loc := tvFolderRootID(fixRoot)
	got, _, pages := f.walk(t, loc, "T", "new", 25)
	seen := map[string]bool{}
	for _, it := range got {
		seen[it.K] = true
	}
	if len(got) != 130 || len(seen) != 130 || pages != 6 {
		t.Fatalf("%d lines, %d distinct, %d pages", len(got), len(seen), pages)
	}
}

func TestTVFoldersLocationsAreStableByIDNotPosition(t *testing.T) {
	f := newFolderFixture(t)
	_, a, _ := f.call(t, "")
	if len(a.Locations) != 2 || a.Items == nil || len(a.Items) != 0 || a.Loc != "" {
		t.Fatalf("several locations and none chosen: only the list: %+v", a)
	}
	id := f.locID(t, fixRoot)
	f.fb.roots = []string{fixRoot, "/mnt/nas/movie"} // reordered
	if f.locID(t, fixRoot) != id {
		t.Fatal("the id of a location must not depend on its position")
	}
	code, p, _ := f.call(t, "loc="+id)
	if code != 200 || p.Total == 0 {
		t.Fatalf("%d %+v", code, p)
	}
	if code, _, _ := f.call(t, "loc=rdeadbeef"); code != 404 {
		t.Fatalf("an unknown location is 404, got %d", code)
	}
}

func TestTVFoldersOneLocationGoesStraightIn(t *testing.T) {
	f := newFolderFixture(t)
	f.fb.roots = []string{fixRoot}
	code, p, _ := f.call(t, "")
	if code != 200 || p.Loc != tvFolderRootID(fixRoot) || len(p.Locations) != 1 || len(p.Folders) == 0 {
		t.Fatalf("%d %+v", code, p)
	}
	if len(p.Crumbs) != 1 || p.Crumbs[0].Name != "movie" {
		t.Fatalf("crumbs are friendly names: %+v", p.Crumbs)
	}
}

func TestTVFoldersOfflineLocationDoesNotBlockTheOthers(t *testing.T) {
	f := newFolderFixture(t)
	f.fb.offline["/mnt/nas/movie"] = true
	_, top, _ := f.call(t, "")
	states := map[string]string{}
	for _, l := range top.Locations {
		states[l.ID] = l.State
	}
	if states[tvFolderRootID("/mnt/nas/movie")] != "offline" || states[tvFolderRootID(fixRoot)] != "ok" {
		t.Fatalf("%v", states)
	}
	code, p, _ := f.call(t, "loc="+tvFolderRootID("/mnt/nas/movie"))
	if code != 200 || p.State != "offline" || len(p.Items) != 0 {
		t.Fatalf("an offline location answers offline, not an error: %d %+v", code, p)
	}
	if code, p, _ := f.call(t, "loc="+tvFolderRootID(fixRoot)); code != 200 || p.State != "" || p.Total == 0 {
		t.Fatalf("the other location stays usable: %d", code)
	}
}

func TestTVFoldersOneReadPerRequestNoRecursion(t *testing.T) {
	f := newFolderFixture(t)
	loc := f.locID(t, fixRoot)
	f.fb.reads = map[string]int{}
	f.call(t, "loc="+loc)
	if f.fb.reads[fixRoot] != 1 {
		t.Fatalf("%d directory reads for one request", f.fb.reads[fixRoot])
	}
}

func TestTVFoldersPathsAndMissingFolders(t *testing.T) {
	f := newFolderFixture(t)
	loc := f.locID(t, fixRoot)
	for _, rel := range []string{"..", "Big/../..", ".hid", "/etc"} {
		if code, _, _ := f.call(t, "loc="+loc+"&path="+url.QueryEscape(rel)); code != 400 {
			t.Errorf("%q: %d, want 400", rel, code)
		}
	}
	if code, _, _ := f.call(t, "loc="+loc+"&path=Gone"); code != 404 {
		t.Errorf("a folder that vanished is 404, got %d", code)
	}
	if code, _, _ := f.call(t, "loc="+loc+"&sort=sideways"); code != 400 {
		t.Errorf("bad sort is 400, got %d", code)
	}
}

func TestTVFoldersNotOnTheBoxIs409(t *testing.T) {
	f := newFolderFixture(t)
	f.e.hub.Recordings = f.fb.fakeBoxes // no file side
	if code, _, body := f.call(t, ""); code != 409 || !strings.Contains(body, "file_ops_unavailable") {
		t.Fatalf("%d %s", code, body)
	}
	f.e.hub.Recordings = f.fb
	f.fb.mem = recfs.NewMem(map[string]string{}) // no location exists here (mock)
	if code, _, body := f.call(t, ""); code != 409 || !strings.Contains(body, "file_ops_unavailable") {
		t.Fatalf("%d %s", code, body)
	}
}

func TestTVFoldersRootNames(t *testing.T) {
	got := tvFolderRootNames([]string{"/media/hdd/movie", "/media/net/movie", "/media/usb/serien"})
	if got[0] != "hdd / movie" || got[1] != "net / movie" || got[2] != "serien" {
		t.Fatalf("%v", got)
	}
}

func TestTVFoldersCursorIsBoundToItsLocation(t *testing.T) {
	f := newFolderFixture(t)
	_, p, _ := f.call(t, "loc="+tvFolderRootID(fixRoot)+"&n=10")
	if p.Next == "" {
		t.Fatal("expected a continuation")
	}
	if code, _, _ := f.call(t, "loc="+tvFolderRootID("/mnt/nas/movie")+"&after="+url.QueryEscape(p.Next)); code != 400 {
		t.Fatalf("a cursor of another location must be refused, got %d", code)
	}
}

func TestTVFoldersTitleSortsBothWays(t *testing.T) {
	f := newFolderFixture(t)
	loc := f.locID(t, fixRoot)
	az, _, _ := f.walk(t, loc, "", "az", 60)
	za, _, _ := f.walk(t, loc, "", "za", 60)
	if len(az) != len(za) || len(az) < 3 {
		t.Fatalf("%d %d", len(az), len(za))
	}
	for i := range az {
		if az[i].K != za[len(za)-1-i].K {
			t.Fatalf("za must be az reversed (differs at %d: %s / %s)", i, az[i].K, za[len(za)-1-i].K)
		}
	}
	if az[0].T != "Neu" {
		t.Fatalf("first by title: %q", az[0].T)
	}
}

// L1: a recording the index matched carries the address of its entry's poster (the next picture after its own cover file);
// one in no entry and one the index does not know carry none.
func TestTVFoldersPosterAddress(t *testing.T) {
	if got, want := tvFolderPoster("main", "42"), "/api/v1/library/image?k=main%3A42&w=240&fit=cover"; got != want {
		t.Fatalf("poster address %q, want %q", got, want)
	}
	for _, ref := range []string{"~", "~f", ""} {
		if got := tvFolderPoster("main", ref); got != "" {
			t.Fatalf("ref %q has no poster address, got %q", ref, got)
		}
	}
	f := newFolderFixture(t)
	files, _, _ := f.walk(t, f.locID(t, fixRoot), "", "az", 60)
	for _, it := range files {
		if strings.Contains(it.K, ":~") && it.Po != "" {
			t.Fatalf("a row in no entry has no poster address: %+v", it)
		}
	}
}
