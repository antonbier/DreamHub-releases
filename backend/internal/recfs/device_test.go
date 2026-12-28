package recfs

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCheckSameFSOnMem(t *testing.T) {
	m := NewMem(map[string]string{"/media/hdd/movie/a.ts": "x", "/media/hdd/movie/nas/x.ts": "y"})
	if err := CheckSameFS(m, "/media/hdd/movie/a.ts", "/media/hdd/movie/new/sub"); err != nil {
		t.Fatalf("same mount, new folder: %v", err)
	}
	m.SetMount("/media/hdd/movie/nas", "nas")
	if err := CheckSameFS(m, "/media/hdd/movie/a.ts", "/media/hdd/movie/nas"); !errors.Is(err, ErrOtherFilesystem) {
		t.Fatalf("onto the share: %v", err)
	}
	if err := CheckSameFS(m, "/media/hdd/movie/a.ts", "/media/hdd/movie/nas/new"); !errors.Is(err, ErrOtherFilesystem) {
		t.Fatalf("a new folder on the share: %v", err)
	}
	if err := CheckSameFS(m, "/media/hdd/movie/nas/x.ts", "/media/hdd/movie"); !errors.Is(err, ErrOtherFilesystem) {
		t.Fatalf("off the share: %v", err)
	}
	m.SetMount("/media/hdd/movie/nas", "") // the share went away
	if err := CheckSameFS(m, "/media/hdd/movie/nas/x.ts", "/media/hdd/movie/nas/b"); !errors.Is(err, ErrOtherFilesystem) {
		t.Fatalf("a mount that cannot be read: %v", err)
	}
	moves := []Move{{From: "/media/hdd/movie/a.ts", To: "/media/hdd/movie/k/a.ts"}, {From: "/media/hdd/movie/a.ts", To: "/media/hdd/movie/nas/a.ts"}}
	if err := CheckMovesSameFS(m, moves); !errors.Is(err, ErrOtherFilesystem) {
		t.Fatalf("one move of a plan crosses: %v", err)
	}
}

func TestOSMountKey(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("mountinfo is Linux")
	}
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.ts"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckSameFS(OS{}, filepath.Join(dir, "a.ts"), filepath.Join(sub, "new")); err != nil {
		t.Fatalf("a folder of the same disk: %v", err)
	}
	if err := CheckSameFS(OS{}, filepath.Join(dir, "a.ts"), "/proc/self"); !errors.Is(err, ErrOtherFilesystem) {
		t.Fatalf("/proc is another mount: %v", err)
	}
	if got := unescapeMount(`/media/my\040share`); got != "/media/my share" {
		t.Fatalf("unescape: %q", got)
	}
}

func TestIdentityChangesWhenAFolderBecomesALink(t *testing.T) {
	tmp := t.TempDir()
	a, other := filepath.Join(tmp, "A"), filepath.Join(tmp, "other")
	for _, d := range []string{a, filepath.Join(other, "B")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	target := filepath.Join(a, "B") // not there yet: the identity is that of A
	before := Identity(OS{}, target)
	if err := os.Remove(a); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, a); err != nil {
		t.Skip("symlinks not supported here:", err)
	}
	if after := Identity(OS{}, target); after == before {
		t.Fatalf("A became a link to another folder, the identity must differ: %q", after)
	}
}

func TestIdentityOnMem(t *testing.T) {
	m := NewMem(map[string]string{"/media/hdd/movie/a.ts": "x"})
	same := Identity(m, "/media/hdd/movie/new")
	m.SetMount("/media/hdd/movie", "nas")
	if Identity(m, "/media/hdd/movie/new") == same {
		t.Fatal("a mount appearing changes the identity")
	}
	m.SetMount("/media/hdd/movie", "")
	if Identity(m, "/media/hdd/movie/new") != "unreadable" {
		t.Fatal("an unreadable mount has its own identity")
	}
}

func TestVideoFiles(t *testing.T) {
	for name, want := range map[string]string{"a.mp4": "MP4", "A.MKV": "MKV", "a.Mp4": "MP4", "a.ts": "", "a.avi": "", "mp4": "", "a.mp4.trash": ""} {
		if got := VideoFormat(name); got != want {
			t.Errorf("VideoFormat(%q) = %q, want %q", name, got, want)
		}
	}
	m := NewMem(map[string]string{"/m/a.mp4": "v", "/m/b.mp4": "v", "/n/b.mp4": "taken"})
	if mv, err := PlanMoveVideo(m, "/m/a.mp4", "/n/new"); err != nil || len(mv) != 1 || mv[0].To != "/n/new/a.mp4" {
		t.Errorf("plan: %v %v", mv, err)
	}
	if _, err := PlanMoveVideo(m, "/m/b.mp4", "/n"); !errors.Is(err, ErrTargetExists) {
		t.Errorf("name taken: %v", err)
	}
	if _, err := PlanMoveVideo(m, "/m/a.mp4", "/m"); !errors.Is(err, ErrSameName) {
		t.Errorf("same folder: %v", err)
	}
	if _, err := PlanMoveVideo(m, "/m/none.mp4", "/n"); !errors.Is(err, ErrNotARecording) {
		t.Errorf("missing: %v", err)
	}
	if _, err := PlanMoveVideo(m, "/m/a.ts", "/n"); !errors.Is(err, ErrNotARecording) {
		t.Errorf("not a video: %v", err)
	}
}

func TestTrashOfVideoFiles(t *testing.T) {
	m := NewMem(map[string]string{"/m/a.mp4": "v", "/m/B.MKV": "v", "/m/c.ts": "t", "/m/c.ts.meta": "x"})
	mv, err := PlanTrash(m, "/m/a.mp4")
	if err != nil || mv.To != "/m/a.mp4.trash" {
		t.Fatalf("plan: %v %v", mv, err)
	}
	if err := Apply(m, []Move{mv}); err != nil {
		t.Fatal(err)
	}
	if _, err := PlanTrash(m, "/m/a.mp4"); !errors.Is(err, ErrNotARecording) {
		t.Errorf("gone: %v", err)
	}
	if rs, err := PlanRestore(m, "/m/a.mp4.trash"); err != nil || rs.To != "/m/a.mp4" {
		t.Errorf("restore: %v %v", rs, err)
	}
	if _, err := PlanRestore(m, "/m/a.avi.trash"); !errors.Is(err, ErrNotInTrash) {
		t.Errorf("not a supported format: %v", err)
	}
	m.Put("/m/a.mp4", "again") // a video of the same name exists again
	if files, err := PlanEmpty(m, "/m/a.mp4.trash"); err != nil || len(files) != 1 || files[0] != "/m/a.mp4.trash" {
		t.Errorf("empty: %v %v", files, err)
	}
	items, err := ListTrash(m, []string{"/m"})
	if err != nil || len(items) != 1 || items[0].Kind != "video" || items[0].Format != "MP4" || items[0].Title != "a.mp4" || items[0].Size != 1 {
		t.Errorf("list: %+v %v", items, err)
	}
}

func TestPlanRenameVideo(t *testing.T) {
	m := NewMem(map[string]string{
		"/m/Film.mp4": "v", "/m/Film.de.srt": "s", "/m/Film.en.forced.srt": "s", "/m/Film.nfo": "n", "/m/Film-poster.jpg": "p",
		"/m/Film 2.mp4": "v2", "/m/Film 2.srt": "s2",
		"/m/Dop.mp4": "a", "/m/Dop.ts": "b", "/m/Dop.srt": "c", "/m/Dop.nfo": "d",
		"/m/Gleich.MKV": "k", "/m/Gleich.jpg": "j",
	})
	rn, err := PlanRenameVideo(m, "/m/Film.mp4", "Neu")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, mv := range rn.Moves {
		got = append(got, strings.TrimPrefix(mv.From, "/m/")+">"+strings.TrimPrefix(mv.To, "/m/"))
	}
	want := "Film-poster.jpg>Neu-poster.jpg Film.de.srt>Neu.de.srt Film.en.forced.srt>Neu.en.forced.srt Film.nfo>Neu.nfo Film.mp4>Neu.mp4"
	if strings.Join(got, " ") != want || len(rn.Kept) != 0 {
		t.Errorf("sole owner: %v kept %v", got, rn.Kept) // "Film 2.*" and the trashed file are not companions
	}
	// Another file of the same stem (a recording): the companions stay and are named.
	rn, err = PlanRenameVideo(m, "/m/Dop.mp4", "Anders")
	if err != nil || len(rn.Moves) != 1 || rn.Moves[0].To != "/m/Anders.mp4" || len(rn.Kept) != 2 {
		t.Errorf("shared stem: %+v %v", rn, err)
	}
	// The typed name may carry the extension; its case is kept from the file.
	if rn, err := PlanRenameVideo(m, "/m/Gleich.MKV", "Anders.mkv"); err != nil || rn.Moves[len(rn.Moves)-1].To != "/m/Anders.MKV" {
		t.Errorf("extension typed: %+v %v", rn, err)
	}
	for name, newName := range map[string]string{"/m/Film.mp4": "Film", "/m/Film.mp4 ": "x"} {
		if _, err := PlanRenameVideo(m, name, newName); err == nil {
			t.Errorf("%q → %q must be refused", name, newName)
		}
	}
	if _, err := PlanRenameVideo(m, "/m/Film.mp4", "Film 2"); !errors.Is(err, ErrTargetExists) {
		t.Errorf("a name that is taken: %v", err)
	}
	if _, err := PlanRenameVideo(m, "/m/Film.mp4", "a/b"); !errors.Is(err, ErrInvalidName) {
		t.Errorf("a path: %v", err)
	}
	if _, err := PlanRenameVideo(m, "/m/Dop.ts", "x"); !errors.Is(err, ErrNotARecording) {
		t.Errorf("a recording is not a video file: %v", err)
	}
}

// Codex review of M3: names that look like sidecars of a recording but are
// other files, and files whose owner is unclear.
func TestRecordingOwnershipWithVideosOfTheSameStem(t *testing.T) {
	m := NewMem(map[string]string{
		"/m/Film.ts.trash": "t", "/m/Film.ts.mp4": "v1", "/m/Film.ts.MKV.trash": "v2",
		"/m/Film.ts.meta": "x", "/m/Film.eit": "e",
		"/m/Film.jpg": "j", "/m/Film.nfo": "n", "/m/Film.mp4": "v3",
	})
	files, err := PlanEmpty(m, "/m/Film.ts.trash")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(files, " ")
	for _, bad := range []string{"Film.ts.mp4", "Film.ts.MKV.trash", "Film.jpg", "Film.nfo", "Film.mp4"} {
		if strings.Contains(got, bad) {
			t.Errorf("emptying the trashed recording must not take %s: %s", bad, got)
		}
	}
	if !strings.Contains(got, "Film.ts.meta") || !strings.Contains(got, "Film.eit") || !strings.HasSuffix(got, "Film.ts.trash") {
		t.Errorf("its own files go: %s", got)
	}
	// A live recording with a video of the same stem: artwork and nfo are shared and stay.
	m = NewMem(map[string]string{"/m/Film.ts": "t", "/m/Film.ts.meta": "x", "/m/Film.eit": "e", "/m/Film.jpg": "j", "/m/Film.nfo": "n", "/m/Film.mp4": "v"})
	fl, err := Files(m, "/m/Film.ts")
	if err != nil || len(fl) != 3 {
		t.Errorf("shared artwork stays: %v %v", fl, err)
	}
	// Without the video they belong to the recording as before.
	m = NewMem(map[string]string{"/m/Film.ts": "t", "/m/Film.ts.meta": "x", "/m/Film.jpg": "j", "/m/Film.nfo": "n"})
	if fl, _ := Files(m, "/m/Film.ts"); len(fl) != 4 {
		t.Errorf("sole owner: %v", fl)
	}
}

func TestVideoRenameCompanionOwnership(t *testing.T) {
	kept := func(files map[string]string, from, to string) (moves, keptN int) {
		m := NewMem(files)
		rn, err := PlanRenameVideo(m, from, to)
		if err != nil {
			t.Fatalf("%s: %v", from, err)
		}
		return len(rn.Moves), len(rn.Kept)
	}
	// Film.en.mkv could own Film.en.srt as well.
	if mv, k := kept(map[string]string{"/m/Film.mp4": "a", "/m/Film.en.mkv": "b", "/m/Film.en.srt": "c"}, "/m/Film.mp4", "New"); mv != 1 || k != 1 {
		t.Errorf("a second owner by a longer stem: moves %d kept %d", mv, k)
	}
	// A video with the new name is there: the subtitle would get a second possible owner.
	if mv, k := kept(map[string]string{"/m/Film.mp4": "a", "/m/Film.srt": "c", "/m/New.TS": "t"}, "/m/Film.mp4", "New"); mv != 1 || k != 1 {
		t.Errorf("a possible owner at the destination: moves %d kept %d", mv, k)
	}
	if mv, k := kept(map[string]string{"/m/Film.mp4": "a", "/m/Film.srt": "c", "/m/new.mkv": "t"}, "/m/Film.mp4", "New"); mv != 1 || k != 1 {
		t.Errorf("the destination owner differs in letter case: moves %d kept %d", mv, k)
	}
	// Nobody else: the subtitle goes along.
	if mv, k := kept(map[string]string{"/m/Film.mp4": "a", "/m/Film.srt": "c", "/m/Film.2.srt": "d", "/m/Other.mp4": "e"}, "/m/Film.mp4", "New"); mv != 2 || k != 0 { // Film.2.srt is no subtitle of Film
		t.Errorf("sole owner: moves %d kept %d", mv, k)
	}
	// A typed ".ts" is refused instead of being cut off.
	if _, err := PlanRenameVideo(NewMem(map[string]string{"/m/Film.mp4": "a"}), "/m/Film.mp4", "Concert.ts"); !errors.Is(err, ErrInvalidName) {
		t.Errorf("Concert.ts: %v", err)
	}
}

// Codex review round 4: files that look like a recording's sidecars but are
// other main files, trashed owners, dotted titles.
func TestSidecarsAndOwnersRound4(t *testing.T) {
	// Film.ts.ts, Film.ts.avi: other files, never taken with a recording or its trash.
	m := NewMem(map[string]string{"/m/Film.ts.trash": "t", "/m/Film.ts.ts": "a", "/m/Film.ts.avi": "b", "/m/Film.ts.meta": "x"})
	files, err := PlanEmpty(m, "/m/Film.ts.trash")
	if err != nil || strings.Contains(strings.Join(files, " "), "Film.ts.ts") || strings.Contains(strings.Join(files, " "), "Film.ts.avi") {
		t.Errorf("emptying must not take other main files: %v %v", files, err)
	}
	// A trashed video still owns its companions: they stay when the recording moves.
	m = NewMem(map[string]string{"/m/Film.ts": "t", "/m/Film.ts.meta": "x", "/m/Film.jpg": "j", "/m/Film.Mp4.trash": "v"})
	if fl, _ := Files(m, "/m/Film.ts"); len(fl) != 2 {
		t.Errorf("a trashed video owns the artwork: %v", fl)
	}
	// The stem of the video is compared in any letter case.
	m = NewMem(map[string]string{"/m/FILM.ts": "t", "/m/FILM.ts.meta": "x", "/m/FILM.jpg": "j", "/m/film.MKV": "v"})
	if fl, _ := Files(m, "/m/FILM.ts"); len(fl) != 2 {
		t.Errorf("letter case: %v", fl)
	}
	// Dotted titles: Film.2.srt is no subtitle of Film (a number is no language).
	for name, files := range map[string]map[string]string{
		"number":          {"/m/Film.2.mp4": "a", "/m/Film.2.srt": "b", "/m/Film.mkv": "c"},
		"quality":         {"/m/Film.1080p.mp4": "a", "/m/Film.1080p.srt": "b", "/m/Film.mkv": "c"},
		"name with a dot": {"/m/Mr. Robot.mp4": "a", "/m/Mr. Robot.srt": "b", "/m/Mr.mkv": "c"},
	} {
		var from string
		for f := range files {
			if strings.HasSuffix(f, ".mp4") {
				from = f
			}
		}
		rn, err := PlanRenameVideo(NewMem(files), from, "New")
		if err != nil || len(rn.Moves) != 2 || len(rn.Kept) != 0 {
			t.Errorf("%s: moves %d kept %v %v", name, len(rn.Moves), rn.Kept, err)
		}
	}
	// Language and flags are peeled: Film.en.forced.srt could belong to Film.en.
	rn, _ := PlanRenameVideo(NewMem(map[string]string{"/m/Film.mp4": "a", "/m/Film.en.forced.srt": "b", "/m/Film.en.mkv": "c"}), "/m/Film.mp4", "New")
	if len(rn.Kept) != 1 {
		t.Errorf("the language stem is a possible owner: %+v", rn)
	}
	// An empty source stem is refused.
	if _, err := PlanRenameVideo(NewMem(map[string]string{"/m/.mp4": "a", "/m/.srt": "b"}), "/m/.mp4", "New"); !errors.Is(err, ErrInvalidName) {
		t.Errorf("empty stem: %v", err)
	}
}

// A rename never replaces (Codex review, NAS scenario: another client creates the
// target after the last look), and a rollback that fails says so.
type blindOS struct {
	OS
	blind    map[string]bool // paths Lstat claims are not there
	failBack map[string]bool // renames whose target (the old place) cannot be written
}

func (b blindOS) Lstat(name string) (os.FileInfo, error) {
	if b.blind[name] {
		return nil, os.ErrNotExist
	}
	return b.OS.Lstat(name)
}

func (b blindOS) Rename(from, to string) error {
	if b.failBack[to] {
		return errors.New("the share went away")
	}
	return b.OS.Rename(from, to)
}

func TestApplyNeverReplaces(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	a, b, taken := write("a.ts", "A"), write("b.ts", "B"), write("taken.ts", "OTHER")

	// The target is there and the look says so.
	if err := Apply(OS{}, []Move{{From: a, To: taken}}); !errors.Is(err, ErrTargetExists) || read(a) != "A" || read(taken) != "OTHER" {
		t.Fatalf("existing target: %v", err)
	}
	// The target appears after the last look (Lstat is blind to it): the rename itself refuses.
	blind := blindOS{OS: OS{}, blind: map[string]bool{taken: true}}
	if err := Apply(blind, []Move{{From: a, To: taken}}); !errors.Is(err, ErrTargetExists) || read(a) != "A" || read(taken) != "OTHER" {
		t.Fatalf("late target: %v (a=%q taken=%q)", err, read(a), read(taken))
	}
	// Second move fails late: the first goes back; where going back fails the error names the file.
	one := filepath.Join(dir, "one.ts")
	both := blindOS{OS: OS{}, blind: map[string]bool{taken: true}, failBack: map[string]bool{b: true}}
	err := Apply(both, []Move{{From: b, To: one}, {From: a, To: taken}})
	if !errors.Is(err, ErrTargetExists) || !strings.Contains(err.Error(), one) {
		t.Fatalf("a failed rollback must be named: %v", err)
	}
	if read(one) != "B" {
		t.Errorf("the file stays where it was moved to: %q", read(one))
	}
	// A directory is not renamed onto an existing one either.
	d1, d2 := filepath.Join(dir, "d1"), filepath.Join(dir, "d2")
	os.Mkdir(d1, 0o755)
	os.Mkdir(d2, 0o755)
	if err := (OS{}).Rename(d1, d2); err == nil {
		t.Error("a folder must not replace a folder")
	}
}

func TestOwnersRound5(t *testing.T) {
	// Film-poster.jpg could be the picture of Film-poster.mp4: it stays.
	rn, err := PlanRenameVideo(NewMem(map[string]string{"/m/Film.mp4": "a", "/m/Film-poster.mp4": "b", "/m/Film-poster.jpg": "c"}), "/m/Film.mp4", "New")
	if err != nil || len(rn.Moves) != 1 || len(rn.Kept) != 1 {
		t.Errorf("the other video's picture: %+v %v", rn, err)
	}
	// A "Film.TS.trash" is another file with the same stem: the artwork is shared.
	m := NewMem(map[string]string{"/m/Film.ts": "t", "/m/Film.ts.meta": "x", "/m/Film.jpg": "j", "/m/Film.TS.trash": "v"})
	if fl, _ := Files(m, "/m/Film.ts"); len(fl) != 2 {
		t.Errorf("the artwork stays: %v", fl)
	}
}

// Codex round 6: ownership per name, the fallback rename, folders in Mem.
func TestOwnershipPerNameRound6(t *testing.T) {
	// Emptying Film.ts.trash must not take another video's picture or subtitle.
	for name, files := range map[string]map[string]string{
		"other video's poster": {"/m/Film.ts.trash": "t", "/m/Film.ts.meta": "x", "/m/Film-poster.mp4": "v", "/m/Film-poster.jpg": "j"},
		"video called Film.ts": {"/m/Film.ts.trash": "t", "/m/Film.ts.meta": "x", "/m/Film.ts.mp4": "v", "/m/Film.ts.en.srt": "s"},
	} {
		got, err := PlanEmpty(NewMem(files), "/m/Film.ts.trash")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, f := range got {
			if strings.Contains(f, "poster") || strings.HasSuffix(f, ".srt") || strings.HasSuffix(f, ".mp4") {
				t.Errorf("%s: must not delete %s (%v)", name, f, got)
			}
		}
		if len(got) != 2 {
			t.Errorf("%s: its own files go: %v", name, got)
		}
	}
	// The box's own files and a recording's own artwork still go with it.
	m := NewMem(map[string]string{"/m/Film.ts": "t", "/m/Film.ts.meta": "x", "/m/Film.ts.cuts": "c", "/m/Film.ts.ap": "a", "/m/Film.eit": "e", "/m/Film.jpg": "j", "/m/Film-poster.jpg": "p", "/m/Other.ts": "o"})
	if fl, _ := Files(m, "/m/Film.ts"); len(fl) != 7 {
		t.Errorf("a plain recording keeps all its files: %v", fl)
	}
	// Mixed letter case in a rename: FILM.en.SRT is a companion of Film.MP4 and goes along or is named.
	rn, err := PlanRenameVideo(NewMem(map[string]string{"/m/Film.MP4": "a", "/m/FILM.en.SRT": "b"}), "/m/Film.MP4", "New")
	if err != nil || len(rn.Moves)+len(rn.Kept) != 2 {
		t.Errorf("mixed case: %+v %v", rn, err)
	}
	// Mem: a folder that exists only through its files is not replaced.
	mm := NewMem(map[string]string{"/x/a.mp4": "1", "/y/a.mp4": "2"})
	if err := mm.Rename("/x", "/y"); !errors.Is(err, ErrTargetExists) {
		t.Errorf("a folder onto a folder: %v", err)
	}
	if !IsPlayable("Clip.TS") || !IsPlayable("a.MKV") || IsPlayable("a.jpg") {
		t.Error("IsPlayable")
	}
}

func TestRenameAfterLook(t *testing.T) {
	dir := t.TempDir()
	w := func(n, d string) string {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte(d), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := w("a.ts", "A"), w("b.ts", "B")
	if err := renameAfterLook(a, b); !errors.Is(err, ErrTargetExists) {
		t.Fatalf("existing target: %v", err)
	}
	c := filepath.Join(dir, "c.ts")
	if err := renameAfterLook(a, c); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(a); err == nil {
		t.Error("the old name must be gone")
	}
	if got, _ := os.ReadFile(c); string(got) != "A" {
		t.Errorf("content %q", got)
	}
	// A folder is renamed after a look.
	d1, d2 := filepath.Join(dir, "d1"), filepath.Join(dir, "d2")
	os.Mkdir(d1, 0o755)
	if err := renameAfterLook(d1, d2); err != nil {
		t.Errorf("folder: %v", err)
	}
}
