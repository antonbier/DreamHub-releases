package recfs

import (
	"errors"
	"io/fs"
	"reflect"
	"slices"
	"testing"
)

const dir = "/media/hdd/movie"

// A real recording's full sidecar set (the #11 live test), a neighbour whose
// name starts with the same text, a non-recording, and a subfolder.
func sample() *Mem {
	return NewMem(map[string]string{
		dir + "/Lucky Rich.ts":           "video",
		dir + "/Lucky Rich.ts.ap":        "ap",
		dir + "/Lucky Rich.ts.cuts":      "c",
		dir + "/Lucky Rich.ts.meta":      "1:0:1:…\nLucky Rich Dreams\ndesc\n1780944521\n",
		dir + "/Lucky Rich.ts.sc":        "sc",
		dir + "/Lucky Rich.eit":          "eit",
		dir + "/Lucky Rich.jpg":          "jpg",
		dir + "/Lucky Rich.backdrop.jpg": "bd",
		dir + "/Lucky Rich.2.ts":         "another recording",
		dir + "/Lucky Rich.2.ts.meta":    "x\nLucky Rich 2\n",
		dir + "/Mias Mantel.mkv":        "not a recording",
		dir + "/Serie/Folge 1.ts":        "v",
	})
}

func TestFiles_TakesTheSidecarsNotTheNeighbour(t *testing.T) {
	got, err := Files(sample(), dir+"/Lucky Rich.ts")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		dir + "/Lucky Rich.ts", dir + "/Lucky Rich.backdrop.jpg", dir + "/Lucky Rich.eit", dir + "/Lucky Rich.jpg",
		dir + "/Lucky Rich.ts.ap", dir + "/Lucky Rich.ts.cuts", dir + "/Lucky Rich.ts.meta", dir + "/Lucky Rich.ts.sc",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Files() =\n%v\nwant\n%v", got, want)
	}
	// Kodi's files for the video (R6) belong to it; the neighbour's don't.
	fsys := sample()
	for _, n := range []string{"Lucky Rich.nfo", "Lucky Rich-poster.jpg", "Lucky Rich-fanart.png", "Lucky Rich-clearlogo.png", "Lucky Rich.2.nfo"} {
		fsys.Put(dir+"/"+n, "kodi")
	}
	got, _ = Files(fsys, dir+"/Lucky Rich.ts")
	if len(got) != len(want)+4 {
		t.Errorf("Kodi's files go with the recording: %v", got)
	}
	if _, err := Files(sample(), dir+"/Mias Mantel.mkv"); !errors.Is(err, ErrNotARecording) {
		t.Errorf("a .mkv is not a recording, got %v", err)
	}
}

func TestPlanRenameAndApply(t *testing.T) {
	fsys := sample()
	moves, err := PlanRename(fsys, dir+"/Lucky Rich.ts", "Lucky Rich Dreams (2018)")
	if err != nil {
		t.Fatal(err)
	}
	if len(moves) != 8 || moves[len(moves)-1].To != dir+"/Lucky Rich Dreams (2018).ts" {
		t.Fatalf("expected 8 moves, main file last: %+v", moves)
	}
	for _, m := range moves {
		if m.From == dir+"/Lucky Rich.2.ts" {
			t.Fatal("the neighbouring recording must not be renamed")
		}
	}
	before := len(fsys.Paths())
	if err := Apply(fsys, moves); err != nil {
		t.Fatal(err)
	}
	if len(fsys.Paths()) != before {
		t.Error("a rename must not change the number of files")
	}
	for _, p := range []string{dir + "/Lucky Rich Dreams (2018).backdrop.jpg", dir + "/Lucky Rich Dreams (2018).ts.meta", dir + "/Lucky Rich.2.ts"} {
		if _, err := fsys.Lstat(p); err != nil {
			t.Errorf("%s should exist after the rename", p)
		}
	}
}

func TestPlanRename_Rejects(t *testing.T) {
	fsys := sample()
	for name, want := range map[string]error{
		"":                                   ErrInvalidName,
		"a/b":                                ErrInvalidName,
		"..":                                 ErrInvalidName,
		".hidden":                            ErrInvalidName,
		"bad\nname":                          ErrInvalidName,
		"Lucky Rich":                         ErrSameName,
		"Lucky Rich.2":                       ErrTargetExists, // would collide with the neighbour
		string(make([]byte, MaxNameBytes+1)): ErrInvalidName,
	} {
		if _, err := PlanRename(fsys, dir+"/Lucky Rich.ts", name); !errors.Is(err, want) {
			t.Errorf("PlanRename(%q): got %v, want %v", name, err, want)
		}
	}
}

// failingFS fails the Nth rename, to prove all-or-nothing.
type failingFS struct {
	*Mem
	failAt, n int
}

func (f *failingFS) Rename(from, to string) error {
	f.n++
	if f.n == f.failAt {
		return fs.ErrPermission
	}
	return f.Mem.Rename(from, to)
}

func TestApply_RollsBackOnFailure(t *testing.T) {
	mem := sample()
	before := mem.Paths()
	fsys := &failingFS{Mem: mem, failAt: 4}
	moves, _ := PlanRename(fsys, dir+"/Lucky Rich.ts", "Neu")
	if err := Apply(fsys, moves); err == nil {
		t.Fatal("expected the failure to surface")
	}
	if got := mem.Paths(); !reflect.DeepEqual(got, before) {
		t.Errorf("a failed rename must leave every file as it was:\n%v\nwant\n%v", got, before)
	}
}

func TestTrashRestoreEmpty(t *testing.T) {
	fsys := sample()
	m, err := PlanTrash(fsys, dir+"/Lucky Rich.ts")
	if err != nil {
		t.Fatal(err)
	}
	if m.To != dir+"/Lucky Rich.ts.trash" {
		t.Fatalf("AMS convention: only the main file gets .trash, got %+v", m)
	}
	if err := Apply(fsys, []Move{m}); err != nil {
		t.Fatal(err)
	}

	items, err := ListTrash(fsys, []string{dir})
	if err != nil || len(items) != 1 {
		t.Fatalf("expected one trashed recording, got %+v, %v", items, err)
	}
	if items[0].Title != "Lucky Rich Dreams" || items[0].OriginalPath != dir+"/Lucky Rich.ts" || items[0].Size == 0 {
		t.Errorf("unexpected trash item: %+v", items[0])
	}

	r, err := PlanRestore(fsys, items[0].Path)
	if err != nil || r.To != dir+"/Lucky Rich.ts" {
		t.Fatalf("restore: %+v, %v", r, err)
	}

	del, err := PlanEmpty(fsys, items[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	if len(del) != 8 || del[len(del)-1] != dir+"/Lucky Rich.ts.trash" {
		t.Fatalf("emptying deletes the 7 sidecars, then the trashed file: %v", del)
	}
	if err := Remove(fsys, del); err != nil {
		t.Fatal(err)
	}
	if _, err := fsys.Lstat(dir + "/Lucky Rich.2.ts"); err != nil {
		t.Error("the neighbouring recording must survive emptying the trash")
	}
	if items, _ := ListTrash(fsys, []string{dir}); len(items) != 0 {
		t.Errorf("trash should be empty, got %+v", items)
	}
}

// A recording with the trashed one's original name exists again: emptying the
// trash entry must not delete it, nor any of its files (review finding, 2026-12-06).
func TestPlanEmpty_RefusesWhenALiveRecordingHasTheSameName(t *testing.T) {
	base := dir + "/Series/Show"
	live, trash := base+".ts", base+".ts.trash"
	fsys := NewMem(map[string]string{
		live: "new", trash: "old", base + ".ts.meta": "meta", base + ".ts.sc": "index",
		base + ".eit": "guide", base + "-poster.png": "art", dir + "/Show.ts": "neighbour",
	})
	before := fsys.Paths()
	if del, err := PlanEmpty(fsys, trash); !errors.Is(err, ErrLiveRecordingExists) || len(del) != 0 {
		t.Fatalf("want a refusal with no deletion list, got %v, %v", del, err)
	}
	if _, err := PlanRestore(fsys, trash); !errors.Is(err, ErrRestoreBlocked) {
		t.Fatalf("restore over the live twin: %v", err)
	}
	if !reflect.DeepEqual(fsys.Paths(), before) {
		t.Fatal("the refusal changed the files")
	}
	// Move the replacement back to its own location. These sidecars belong
	// to the trashed recording and stayed beside it when the box trashed it.
	if err := fsys.Rename(live, base+" 2.ts"); err != nil {
		t.Fatal(err)
	}
	move, err := PlanRestore(fsys, trash)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(fsys, []Move{move}); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{
		live: "old", base + " 2.ts": "new", base + ".ts.meta": "meta", base + ".ts.sc": "index",
		base + ".eit": "guide", base + "-poster.png": "art", dir + "/Show.ts": "neighbour",
	} {
		if got, err := fsys.ReadFile(p); err != nil || string(got) != want {
			t.Errorf("%s: got %q, %v; want %q", p, got, err, want)
		}
	}
}

func TestClean_KeepsPathsInsideTheFolders(t *testing.T) {
	roots := []string{"/media/hdd/movie/"}
	if p, err := Clean("//media/hdd/movie/Serie/Folge 1.ts", roots); err != nil || p != "/media/hdd/movie/Serie/Folge 1.ts" {
		t.Errorf("box path: %q, %v", p, err)
	}
	for _, p := range []string{"/media/hdd/movie/../../etc/passwd", "/etc/enigma2/settings", "/media/hdd/movie"} {
		if _, err := Clean(p, roots); !errors.Is(err, ErrOutsideFolders) {
			t.Errorf("%q must be rejected, got %v", p, err)
		}
	}
}

func TestAvailable(t *testing.T) {
	if !Available(sample(), []string{"/media/hdd/movie/"}) {
		t.Error("folders exist on this FS: available")
	}
	if Available(sample(), []string{"/nowhere/"}) || Available(nil, []string{dir}) {
		t.Error("missing folders or no FS: unavailable")
	}
}

func TestPlanEmpty_RemovesNestedRecordingSidecarsOnly(t *testing.T) {
	base := dir + "/Series/Pilot"
	fsys := NewMem(nil)
	for _, suffix := range []string{".ts.trash", ".ts.meta", ".ts.ap", ".ts.cuts", ".ts.sc",
		".eit", ".nfo", "-poster.png", "-fanart.jpg", "-clearlogo.png", ".backdrop.jpg"} {
		fsys.Put(base+suffix, "trashed")
	}
	neighbours := []string{dir + "/Pilot.ts", base + " 2.ts.meta", base + ".txt"}
	for _, p := range neighbours {
		fsys.Put(p, "keep")
	}
	del, err := PlanEmpty(fsys, base+".ts.trash")
	if err != nil {
		t.Fatal(err)
	}
	if err := Remove(fsys, del); err != nil {
		t.Fatal(err)
	}
	slices.Sort(neighbours)
	if got := fsys.Paths(); !slices.Equal(got, neighbours) {
		t.Fatalf("remaining files: %v, want %v", got, neighbours)
	}
}
