// Package recfs does MediaHub's file operations on recordings: rename, move
// to trash, restore, empty the trash. WebControl has no endpoint that fits
// (ARCHITECTURE.md: moviedelete is a hard delete, moviemove can't rename and
// leaves .backdrop.jpg behind), so this works on the file system directly —
// which only makes sense when DreamHub runs on the box itself.
//
// Rules, from the device findings:
//   - A recording is a ".ts" file plus its sidecars, all in one folder:
//     "<base>.ts", "<base>.ts.*" (.meta, .ap, .sc, .cuts, …), "<base>.eit",
//     cover art "<base>.jpg" / "<base>.backdrop.jpg" / "<base>.png".
//     Deliberately not "everything starting with <base>" (AdvancedMovieSelection's
//     glob): that would also catch "<base>.2.ts", a different recording.
//   - Trash follows AdvancedMovieSelection's convention so the TV's own
//     wastebasket and DreamHub agree: only the main file is renamed to
//     "<base>.ts.trash"; the sidecars stay; emptying deletes all of them.
//     DreamHub implements it itself — AMS is optional.
//   - A multi-file change is all-or-nothing: on the first failure, what was
//     already renamed is renamed back.
//   - Paths come from the box's own listing and must lie inside one of its
//     recording folders; symlinks are never followed or touched.
package recfs

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// FS is the file system recfs works on: the real one (OS) or Mem.
type FS interface {
	ReadDir(name string) ([]fs.DirEntry, error)
	Lstat(name string) (fs.FileInfo, error)
	Rename(from, to string) error
	Remove(name string) error
	ReadFile(name string) ([]byte, error)
	// WriteFile replaces an existing file's content atomically (a temporary
	// file next to it, then a rename), keeping its permissions.
	WriteFile(name string, data []byte) error
	// Mkdir creates one folder (its parent must exist).
	Mkdir(name string) error
	// Create writes a new file; it fails when anything exists at name
	// already, so it can never overwrite (or write through a link).
	Create(name string, data []byte) error
}

// Opener is an FS that opens a file for reading in place — StreamHub
// plays recordings from it, seeking by byte range, without reading them
// whole. OS and Mem have it.
type Opener interface {
	Open(name string) (io.ReadSeekCloser, error)
}

// OS is the real file system.
type OS struct{}

func (OS) Open(name string) (io.ReadSeekCloser, error) { return os.Open(name) }

func (OS) ReadDir(name string) ([]fs.DirEntry, error) { return os.ReadDir(name) }
func (OS) Lstat(name string) (fs.FileInfo, error)     { return os.Lstat(name) }
func (OS) Rename(from, to string) error               { return renameNoReplace(from, to) }
func (OS) Remove(name string) error                   { return os.Remove(name) }
func (OS) ReadFile(name string) ([]byte, error)       { return os.ReadFile(name) }

// Mkdir creates a folder with the usual mode for recording folders (0755,
// set explicitly: DreamHub runs with umask 077, and the box's other
// readers — a Samba share, say — need to see into it).
func (OS) Mkdir(name string) error {
	if err := os.Mkdir(name, 0o755); err != nil {
		return err
	}
	return os.Chmod(name, 0o755)
}

// Create writes a new file with mode 0644 (set explicitly, as Mkdir), via
// O_EXCL: an existing file or link at name is an error, never replaced.
// A failed write leaves nothing behind.
func (OS) Create(name string, data []byte) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(name, 0o644)
	}
	if err != nil {
		_ = os.Remove(name)
	}
	return err
}

func (OS) WriteFile(name string, data []byte) error {
	fi, err := os.Lstat(name)
	if err != nil {
		return err
	}
	tmp := name + ".dreamhub-tmp"
	if err := os.WriteFile(tmp, data, fi.Mode().Perm()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	// Explicitly: DreamHub runs with umask 077, which WriteFile would apply,
	// and the box's other readers (a Samba share, say) expect the old mode.
	if err := os.Chmod(tmp, fi.Mode().Perm()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, name); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Error codes (i18n keys for the client, under "error.media").
var (
	ErrNotARecording  = errors.New("not_a_recording") // not a .ts file, or not found
	ErrOutsideFolders = errors.New("outside_folders") // not inside a recording folder
	ErrInvalidName    = errors.New("invalid_name")    // empty, a path, too long, …
	ErrSameName       = errors.New("same_name")       // nothing would change
	ErrTargetExists   = errors.New("target_exists")   // a file with the new name exists
	ErrNotInTrash     = errors.New("not_in_trash")    // not a ".ts.trash" file
	ErrRestoreBlocked = errors.New("restore_blocked") // the original name is taken again
	// ErrLiveRecordingExists: a recording with the trashed one's original name
	// exists again; emptying the trash entry would delete it and its files too.
	ErrLiveRecordingExists = errors.New("live_recording_exists")
)

// TrashSuffix is AdvancedMovieSelection's trash marker.
const TrashSuffix = ".trash"

// MaxNameBytes keeps "<base>" short enough that its longest sidecar
// ("<base>.backdrop.jpg", "<base>.ts.trash" …) stays under ext4's 255-byte
// file name limit.
const MaxNameBytes = 200

// Move is one file rename.
type Move struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Clean normalizes a path from the box ("//media/hdd/movie/x.ts") and
// checks it lies inside one of the recording folders.
func Clean(p string, roots []string) (string, error) {
	p = path.Clean("/" + strings.TrimLeft(p, "/"))
	for _, r := range roots {
		r = path.Clean("/" + strings.TrimLeft(r, "/"))
		if strings.HasPrefix(p, r+"/") {
			return p, nil
		}
	}
	return "", ErrOutsideFolders
}

// CleanIn is Clean plus a check against symbolic links: every folder
// between the recording folder and p must be a real folder, not a link. A
// link inside the recording folders (e.g. "movie/x -> /etc") would
// otherwise let a file operation reach outside them while the path still
// looks inside.
func CleanIn(fsys FS, p string, roots []string) (string, error) {
	p, err := Clean(p, roots)
	if err != nil {
		return "", err
	}
	for _, r := range roots {
		root := path.Clean("/" + strings.TrimLeft(r, "/"))
		if !strings.HasPrefix(p, root+"/") {
			continue
		}
		for dir := path.Dir(p); dir != root && strings.HasPrefix(dir, root+"/"); dir = path.Dir(dir) {
			fi, err := fsys.Lstat(dir)
			if err != nil {
				return "", err
			}
			if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
				return "", ErrOutsideFolders
			}
		}
		return p, nil
	}
	return "", ErrOutsideFolders
}

// Base returns a recording's base name: "…/X.ts" → "X".
func Base(tsPath string) string { return strings.TrimSuffix(path.Base(tsPath), ".ts") }

// VideoExts are the ordinary video files DreamHub manages besides recordings
// (docs/PLAN_RC113_FEEDBACK.md, M3a): lower case, with the dot. Only these two
// to begin with; the rest of the formats waits for samples and a use.
var VideoExts = []string{".mp4", ".mkv"}

// VideoFormat returns "MP4" or "MKV" for an ordinary video file name of a
// supported extension (any letter case), else "".
func VideoFormat(name string) string {
	ext := strings.ToLower(path.Ext(name))
	for _, e := range VideoExts {
		if ext == e {
			return strings.ToUpper(strings.TrimPrefix(e, "."))
		}
	}
	return ""
}

// IsVideoFile reports whether name is an ordinary video file DreamHub moves
// (a .mp4 or .mkv that no Dreambox recorded). It has no sidecars of its own:
// only the file itself moves (M3a; companions come with M3c).
func IsVideoFile(name string) bool { return VideoFormat(name) != "" }

// IsMainFile reports whether name is the main file of something a move can
// act on: a recording's .ts or an ordinary video file.
func IsMainFile(name string) bool { return strings.HasSuffix(name, ".ts") || IsVideoFile(name) }

// IsPlayable reports whether name is something the box can be playing or
// recording into: a .ts of any letter case, or an ordinary video file. The busy
// checks of folder operations use it (a "Clip.TS" that plays blocks its folder
// although the file actions refuse such a name).
func IsPlayable(name string) bool {
	return strings.HasSuffix(strings.ToLower(name), ".ts") || IsVideoFile(name)
}

// trashedMain returns the original path of a trashed main file: "x.ts.trash" →
// "x.ts", "x.mp4.trash" → "x.mp4" (a video of a supported format, any letter
// case); "" for anything else.
func trashedMain(p string) string {
	if !strings.HasSuffix(p, TrashSuffix) {
		return ""
	}
	orig := strings.TrimSuffix(p, TrashSuffix)
	if strings.HasSuffix(orig, ".ts") || IsVideoFile(orig) {
		return orig
	}
	return ""
}

// otherVideoExts are formats that can own sidecars of the same stem although
// DreamHub does not manage them (yet): a file of one of these next to a video
// makes the owner of a shared-stem sidecar unclear.
var otherVideoExts = []string{".ts", ".avi", ".m4v", ".mov", ".mpg", ".mpeg", ".m2ts", ".mts", ".webm", ".flv", ".wmv", ".iso"}

var subtitleRe = regexp.MustCompile(`(?i)^(\.[a-z]{2,3}(-[a-z0-9]{2,4})?)?(\.(forced|sdh|cc|default))*\.(srt|ass|ssa|sub|idx|vtt)$`)

// videoCompanion reports whether name (a file next to the video "stem.ext")
// looks like that video's own companion: subtitles with an optional language
// and flags, Kodi's nfo and artwork, a bare poster.
func videoCompanion(name, stem string) bool {
	if len(name) < len(stem) || !strings.EqualFold(name[:len(stem)], stem) {
		return false
	}
	rest := name[len(stem):]
	switch strings.ToLower(rest) {
	case ".nfo", ".jpg", ".png", "-poster.jpg", "-poster.png", "-fanart.jpg", "-fanart.png", "-clearlogo.png":
		return true
	}
	return subtitleRe.MatchString(rest)
}

// VideoRename is the plan of renaming one ordinary video file.
type VideoRename struct {
	Moves []Move
	// Kept are companions of the same stem that stay where they are, because
	// another video file shares the stem and the owner is unclear (the
	// preview names them).
	Kept []string
}

// PlanRenameVideo renames the video file at p to newBase (the extension is
// kept as it is). Companions (subtitles, nfo, artwork) go with it only when
// no other video file shares its stem; else they stay and are listed in Kept.
// The video file is the last move.
func PlanRenameVideo(fsys FS, p, newBase string) (VideoRename, error) {
	if !IsVideoFile(p) {
		return VideoRename{}, ErrNotARecording
	}
	if fi, err := fsys.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		return VideoRename{}, ErrNotARecording
	}
	ext := path.Ext(p)
	// "Film.mp4" typed for the file Film.mp4 means the name Film
	newBase = strings.TrimSpace(newBase)
	if strings.EqualFold(path.Ext(newBase), ext) {
		newBase = strings.TrimSpace(strings.TrimSuffix(newBase, path.Ext(newBase)))
	}
	if strings.HasSuffix(newBase, ".ts") { // ValidName would cut it: a video called "x.ts" is not offered
		return VideoRename{}, ErrInvalidName
	}
	newBase, err := ValidName(newBase)
	if err != nil {
		return VideoRename{}, err
	}
	dir, stem := path.Dir(p), strings.TrimSuffix(path.Base(p), ext)
	if strings.TrimSpace(stem) == "" {
		return VideoRename{}, ErrInvalidName // ".mp4": nothing to name companions by
	}
	if newBase == stem {
		return VideoRename{}, ErrSameName
	}
	entries, err := fsys.ReadDir(dir)
	if err != nil {
		return VideoRename{}, err
	}
	// Every main file of the folder by its stem (lower case): what a companion
	// can belong to. The file being renamed is not counted: it is the owner
	// the companion is carried with, if nobody else could be.
	mains := map[string]bool{}
	for _, e := range entries {
		if !e.Type().IsRegular() || e.Name() == path.Base(p) {
			continue
		}
		if st, ok := mainStem(e.Name()); ok {
			mains[strings.ToLower(st)] = true
		}
	}
	unclear := func(name string) bool {
		for _, st := range ownerStems(name) {
			if mains[strings.ToLower(st)] {
				return true
			}
		}
		return false
	}
	var comps []string
	for _, e := range entries {
		if e.Type().IsRegular() && videoCompanion(e.Name(), stem) {
			comps = append(comps, e.Name())
		}
	}
	sort.Strings(comps)
	var out VideoRename
	for _, n := range comps {
		// Another video file (any format, also "Film.en.mkv" for "Film.en.srt") could own
		// it where it is now, or one with the new name could where it goes: it stays.
		if unclear(n) || unclear(newBase+n[len(stem):]) {
			out.Kept = append(out.Kept, path.Join(dir, n))
			continue
		}
		out.Moves = append(out.Moves, Move{From: path.Join(dir, n), To: path.Join(dir, newBase+n[len(stem):])})
	}
	out.Moves = append(out.Moves, Move{From: p, To: path.Join(dir, newBase+ext)})
	for _, m := range out.Moves {
		if _, err := fsys.Lstat(m.To); err == nil {
			return VideoRename{}, ErrTargetExists
		}
	}
	return out, nil
}

// mainStem returns the stem of a main file (a .ts, or a video of a supported
// or other known format), any letter case of the ending.
func mainStem(name string) (string, bool) {
	name = strings.TrimSuffix(name, TrashSuffix) // a trashed main file still owns its companions
	ext := strings.ToLower(path.Ext(name))
	if ext == ".ts" || slicesContains(VideoExts, ext) || slicesContains(otherVideoExts, ext) {
		return strings.TrimSuffix(name, path.Ext(name)), true
	}
	return "", false
}

// artworkSuffixes are the companion endings that follow a stem without a dot.
var artworkSuffixes = []string{"-poster.jpg", "-poster.png", "-fanart.jpg", "-fanart.png", "-clearlogo.png"}

// subtitleExts are the subtitle endings; their names may carry flags and a
// language before the ending ("Film.de.forced.srt").
var subtitleExts = []string{".srt", ".ass", ".ssa", ".sub", ".idx", ".vtt"}

var (
	flagTokenRe = regexp.MustCompile(`(?i)^(forced|sdh|cc|default)$`)
	langTokenRe = regexp.MustCompile(`(?i)^[a-z]{2,3}(-[a-z0-9]{2,4})?$`)
)

// ownerStems lists the stems a companion's name could belong to, following the
// grammar of companion names: a subtitle is "<stem>[.<language>][.<flags>].<ending>",
// so "Film.en.forced.srt" belongs to "Film.en.forced", "Film.en" or "Film", but
// "Film.2.srt" only to "Film.2" and "Film.1080p.srt" only to "Film.1080p" (a
// number is no language); other companions belong to the name without their
// ending, artwork to the name without its suffix.
func ownerStems(name string) []string {
	lower := strings.ToLower(name)
	for _, suf := range artworkSuffixes {
		if strings.HasSuffix(lower, suf) {
			// "Film-poster.jpg" is the artwork of "Film", or a bare picture of "Film-poster.mp4"
			return []string{name[:len(name)-len(suf)], name[:len(name)-len(path.Ext(name))]}
		}
	}
	ext := path.Ext(name)
	core := name[:len(name)-len(ext)]
	if !slicesContains(subtitleExts, strings.ToLower(ext)) {
		return []string{core}
	}
	out := []string{core}
	for {
		i := strings.LastIndex(core, ".")
		if i <= 0 {
			break
		}
		tok := core[i+1:]
		if flagTokenRe.MatchString(tok) {
			core = core[:i]
			out = append(out, core)
			continue
		}
		if langTokenRe.MatchString(tok) {
			core = core[:i]
			out = append(out, core)
		}
		break
	}
	return out
}

func slicesContains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// PlanMoveVideo is the move of one ordinary video file into newDir (which may
// not exist yet — see MissingDirs), under the same name. Only a regular file
// is moved, never a link; nothing is replaced.
func PlanMoveVideo(fsys FS, p, newDir string) ([]Move, error) {
	if !IsVideoFile(p) {
		return nil, ErrNotARecording
	}
	if fi, err := fsys.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		return nil, ErrNotARecording
	}
	newDir = path.Clean(newDir)
	if newDir == path.Dir(p) {
		return nil, ErrSameName
	}
	to := path.Join(newDir, path.Base(p))
	if _, err := fsys.Lstat(to); err == nil {
		return nil, ErrTargetExists
	}
	return []Move{{From: p, To: to}}, nil
}

// belongs reports whether file name is part of the recording with this base.
// others holds the stems (lower case) of every other main file of the folder: a
// video of another format, a trashed one, another recording. A name that is
// itself a main file or a trashed one (Film.ts.mp4, Film.ts.MKV.trash) is
// another file, never a sidecar; and a name that another main file could own as
// well (the artwork Film.jpg with Film.mp4 next to Film.ts, Film-poster.jpg with
// Film-poster.mp4, Film.ts.en.srt with Film.ts.mp4) stays where it is: its owner
// is unclear (docs/PLAN_RC113_FEEDBACK.md, Codex reviews of M3).
func belongs(name, base string, others map[string]bool) bool {
	// A trashed recording of the same name is another recording, not a
	// sidecar of this one (PlanEmpty passes the trashed file as main).
	if name == base+".ts"+TrashSuffix {
		return false
	}
	if name == base+".ts" || name == base+".eit" {
		return true
	}
	unclear := func() bool {
		for _, st := range ownerStems(name) {
			if others[strings.ToLower(st)] {
				return true
			}
		}
		return false
	}
	if strings.HasPrefix(name, base+".ts.") {
		// "Film.ts.mp4", "Film.ts.ts", "Film.ts.avi", "Film.ts.MKV.trash": other files
		if _, isMain := mainStem(name); isMain || strings.HasSuffix(name, TrashSuffix) {
			return false
		}
		// the box's own files (.meta, .ap, .sc, .cuts, ...) are the recording's; a subtitle,
		// nfo or picture behind ".ts." could be another video's
		switch strings.ToLower(path.Ext(name)) {
		case ".nfo", ".jpg", ".png":
			return !unclear()
		}
		if slicesContains(subtitleExts, strings.ToLower(path.Ext(name))) {
			return !unclear()
		}
		return true
	}
	switch name {
	case base + ".jpg", base + ".backdrop.jpg", base + ".png",
		// Kodi's files for one video (docs/RENAME_PLAN.md, R6): they move, go to
		// the trash and come back with the recording.
		base + ".nfo", base + "-poster.jpg", base + "-poster.png", base + "-fanart.jpg", base + "-fanart.png", base + "-clearlogo.png":
		return !unclear()
	}
	return false
}

// otherMains returns the stems (lower case) of the main files of a folder that
// are not this recording's own (its .ts and its trashed one): what could own the
// files that look like the recording's.
func otherMains(entries []fs.DirEntry, base string) map[string]bool {
	out := map[string]bool{}
	for _, e := range entries {
		n := e.Name()
		if !e.Type().IsRegular() || n == base+".ts" || n == base+".ts"+TrashSuffix {
			continue
		}
		if st, ok := mainStem(n); ok {
			out[strings.ToLower(st)] = true
		}
	}
	return out
}

// Covers returns a recording's cover art already on disk — written by
// another plugin next to the recording (confirmed on the reference box:
// "<base>.jpg" and "<base>.backdrop.jpg", ARCHITECTURE.md #11) — as paths,
// "" where there is none. Regular files only, never a link.
func Covers(fsys FS, tsPath string) (poster, backdrop string) {
	dir, base := path.Dir(tsPath), Base(tsPath)
	regular := func(p string) bool {
		fi, err := fsys.Lstat(p)
		return err == nil && fi.Mode().IsRegular() && fi.Size() > 0
	}
	for _, name := range []string{base + ".jpg", base + ".png"} {
		if p := path.Join(dir, name); regular(p) {
			poster = p
			break
		}
	}
	if p := path.Join(dir, base+".backdrop.jpg"); regular(p) {
		backdrop = p
	}
	return poster, backdrop
}

// OwnCover is Covers' poster, but only when it is surely this recording's: a
// video file of another format with the same stem (Film.mp4 or Film.TS next to
// Film.ts) could own the picture just as well, and then it is not offered. Used
// where a picture is shown without the person having asked for this file.
func OwnCover(fsys FS, tsPath string) string {
	// The same rule as CoverFiles, the whole folder read once: no second spelling of "who owns this picture".
	return CoverFiles(fsys, path.Dir(tsPath))[Base(tsPath)]
}

// CoverFiles lists, for the recordings of one folder, the cover file each one has surely of its own (OwnCover for
// a whole folder with one read of it): base name -> the picture file. A recording whose stem another main file
// shares (a video of another format, a trashed one, "Film.TS") is left out.
func CoverFiles(fsys FS, dir string) map[string]string {
	entries, err := fsys.ReadDir(dir)
	if err != nil {
		return nil
	}
	return coverFilesOf(dir, entries)
}

// coverFilesOf is CoverFiles for entries that were read already.
func coverFilesOf(dir string, entries []fs.DirEntry) map[string]string {
	names := map[string]bool{}
	stems := map[string]int{}
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		n := e.Name()
		names[n] = true
		if strings.HasSuffix(n, ".ts"+TrashSuffix) {
			continue // a trashed recording of the same name is not another owner of the picture
		}
		if st, ok := mainStem(n); ok {
			stems[strings.ToLower(st)]++
		}
	}
	out := map[string]string{}
	for _, e := range entries {
		n := e.Name()
		if !e.Type().IsRegular() || !strings.HasSuffix(n, ".ts") {
			continue
		}
		base := strings.TrimSuffix(n, ".ts")
		if stems[strings.ToLower(base)] != 1 {
			continue
		}
		for _, c := range []string{base + ".jpg", base + ".png"} {
			if names[c] {
				out[base] = path.Join(dir, c)
				break
			}
		}
	}
	return out
}

// Files returns every regular file of the recording at tsPath (which must
// exist and be a regular .ts file), main file first.
func Files(fsys FS, tsPath string) ([]string, error) {
	if !strings.HasSuffix(tsPath, ".ts") {
		return nil, ErrNotARecording
	}
	if fi, err := fsys.Lstat(tsPath); err != nil || !fi.Mode().IsRegular() {
		return nil, ErrNotARecording
	}
	return siblings(fsys, path.Dir(tsPath), Base(tsPath), tsPath)
}

func siblings(fsys FS, dir, base, main string) ([]string, error) {
	entries, err := fsys.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := []string{main}
	others := otherMains(entries, base)
	for _, e := range entries {
		full := path.Join(dir, e.Name())
		if full == main || !e.Type().IsRegular() || !belongs(e.Name(), base, others) {
			continue
		}
		out = append(out, full)
	}
	return out, nil
}

// ValidName checks a new base name and returns it trimmed.
func ValidName(name string) (string, error) {
	name = strings.TrimSpace(name)
	name = strings.TrimSuffix(name, ".ts")
	switch {
	case name == "", name == ".", name == "..", strings.HasPrefix(name, "."),
		strings.ContainsAny(name, "/\x00"), !utf8.ValidString(name), len(name) > MaxNameBytes:
		return "", ErrInvalidName
	}
	for _, r := range name {
		if r < 0x20 { // control characters
			return "", ErrInvalidName
		}
	}
	return name, nil
}

// PlanRename lists the moves that rename the recording at tsPath to newBase,
// in the order they'll be applied (main file last). Nothing is changed.
func PlanRename(fsys FS, tsPath, newBase string) ([]Move, error) {
	return PlanRenameTo(fsys, tsPath, path.Dir(tsPath), newBase)
}

// PlanRenameTo is PlanRename into another folder newDir (which may not
// exist yet — see MissingDirs): every file of the recording moves along.
func PlanRenameTo(fsys FS, tsPath, newDir, newBase string) ([]Move, error) {
	newBase, err := ValidName(newBase)
	if err != nil {
		return nil, err
	}
	files, err := Files(fsys, tsPath)
	if err != nil {
		return nil, err
	}
	oldBase := Base(tsPath)
	newDir = path.Clean(newDir)
	if newBase == oldBase && newDir == path.Dir(tsPath) {
		return nil, ErrSameName
	}
	moves := make([]Move, 0, len(files))
	for _, f := range files[1:] {
		moves = append(moves, Move{From: f, To: path.Join(newDir, newBase+strings.TrimPrefix(path.Base(f), oldBase))})
	}
	moves = append(moves, Move{From: tsPath, To: path.Join(newDir, newBase+".ts")})
	for _, m := range moves {
		if _, err := fsys.Lstat(m.To); err == nil {
			return nil, ErrTargetExists
		}
	}
	return moves, nil
}

// MissingDirs lists the folders (outermost first) that moves need and
// that don't exist yet, stopping at an existing folder. A path segment
// that exists but isn't a real folder (a file, a link) is an error: a move
// must never go through a link.
func MissingDirs(fsys FS, moves []Move) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, m := range moves {
		var chain []string
		for dir := path.Dir(m.To); dir != "/" && dir != "." && !seen[dir]; dir = path.Dir(dir) {
			fi, err := fsys.Lstat(dir)
			if err == nil {
				if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
					return nil, ErrOutsideFolders
				}
				break
			}
			chain = append(chain, dir)
		}
		for i := len(chain) - 1; i >= 0; i-- {
			if !seen[chain[i]] {
				seen[chain[i]] = true
				out = append(out, chain[i])
			}
		}
	}
	return out, nil
}

// ApplyInto creates the missing folders, then applies moves — all or
// nothing: on a failure it renames back what it moved and removes the
// folders it created (only if they're empty again).
func ApplyInto(fsys FS, dirs []string, moves []Move) error {
	var made []string
	undo := func() {
		for i := len(made) - 1; i >= 0; i-- {
			_ = fsys.Remove(made[i])
		}
	}
	for _, d := range dirs {
		if err := fsys.Mkdir(d); err != nil {
			undo()
			return err
		}
		made = append(made, d)
	}
	if err := Apply(fsys, moves); err != nil {
		undo()
		return err
	}
	return nil
}

// PlanTrash moves a recording to the trash: only its main file is renamed.
func PlanTrash(fsys FS, tsPath string) (Move, error) {
	if IsVideoFile(tsPath) { // an ordinary video file: the file alone, "x.mp4" → "x.mp4.trash"
		if fi, err := fsys.Lstat(tsPath); err != nil || !fi.Mode().IsRegular() {
			return Move{}, ErrNotARecording
		}
	} else if _, err := Files(fsys, tsPath); err != nil {
		return Move{}, err
	}
	to := tsPath + TrashSuffix
	if _, err := fsys.Lstat(to); err == nil {
		return Move{}, ErrTargetExists
	}
	return Move{From: tsPath, To: to}, nil
}

// PlanRestore takes a recording back out of the trash.
func PlanRestore(fsys FS, trashPath string) (Move, error) {
	to := trashedMain(trashPath)
	if to == "" {
		return Move{}, ErrNotInTrash
	}
	if fi, err := fsys.Lstat(trashPath); err != nil || !fi.Mode().IsRegular() {
		return Move{}, ErrNotInTrash
	}
	if _, err := fsys.Lstat(to); err == nil {
		return Move{}, ErrRestoreBlocked
	}
	return Move{From: trashPath, To: to}, nil
}

// PlanEmpty lists the files deleting a trashed recording removes for good:
// its sidecars, then the trashed main file.
func PlanEmpty(fsys FS, trashPath string) ([]string, error) {
	original := trashedMain(trashPath)
	if original == "" {
		return nil, ErrNotInTrash
	}
	if fi, err := fsys.Lstat(trashPath); err != nil || !fi.Mode().IsRegular() {
		return nil, ErrNotInTrash
	}
	if IsVideoFile(original) {
		// An ordinary video file has no files of its own, so a video of the
		// same name that exists again is another file and stays: only the
		// trashed file goes.
		return []string{trashPath}, nil
	}
	// A recording with the original name can exist again next to the trashed
	// one (a series recorded anew, a restore that was blocked). Its files carry
	// the same base name, so emptying the trash entry would delete it too:
	// refuse, and leave both recordings alone.
	if _, err := fsys.Lstat(original); err == nil {
		return nil, ErrLiveRecordingExists
	}
	files, err := siblings(fsys, path.Dir(trashPath), Base(original), trashPath)
	if err != nil {
		return nil, err
	}
	// Main (trash) file last, so an interrupted run still shows up in the
	// trash rather than leaving orphaned sidecars behind unnoticed.
	return append(files[1:], files[0]), nil
}

// renameAfterLook is the rename for a system without an atomic no-replace
// flag. A regular file is linked to its new name first (a link fails with
// "exists" in one step, so a file that appears at the last instant is not
// overwritten) and the old name is removed after; where links are not possible
// (FAT, exFAT) and for folders it looks first and renames: a file that appears
// in between is a risk the kernel flag does not have.
func renameAfterLook(from, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return ErrTargetExists
	}
	if fi, err := os.Lstat(from); err == nil && fi.Mode().IsRegular() {
		switch err := os.Link(from, to); {
		case err == nil:
			if rerr := os.Remove(from); rerr != nil {
				_ = os.Remove(to) // both names must not stay: back to the one it was
				return rerr
			}
			return nil
		case errors.Is(err, fs.ErrExist):
			return ErrTargetExists
		}
		// no hard links here: look first
	}
	return os.Rename(from, to)
}

// Apply performs moves in order. On the first failure it renames back what
// it already moved and returns the error: all or nothing. A file that is
// there already is never replaced, neither going forward nor coming back; a
// file that could not be put back is named in the error, not swallowed.
func Apply(fsys FS, moves []Move) error {
	for i, m := range moves {
		if _, err := fsys.Lstat(m.To); err == nil {
			return withRollback(ErrTargetExists, rollback(fsys, moves[:i]))
		}
		if err := fsys.Rename(m.From, m.To); err != nil {
			return withRollback(err, rollback(fsys, moves[:i]))
		}
	}
	return nil
}

// rollback renames back what was moved, last first, and returns the files that
// stayed where they were moved to.
func rollback(fsys FS, done []Move) []string {
	var stuck []string
	for i := len(done) - 1; i >= 0; i-- {
		if err := fsys.Rename(done[i].To, done[i].From); err != nil {
			stuck = append(stuck, done[i].To)
		}
	}
	return stuck
}

// withRollback adds the files that could not be put back to the error that
// stopped the moves (errors.Is still finds the first cause).
func withRollback(err error, stuck []string) error {
	if len(stuck) == 0 {
		return err
	}
	return fmt.Errorf("%w (these files could not be put back and stay renamed: %s)", err, strings.Join(stuck, ", "))
}

// Remove deletes files in order, stopping at the first error.
func Remove(fsys FS, files []string) error {
	for _, f := range files {
		if err := fsys.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// TrashItem is one recording in the trash.
type TrashItem struct {
	Path         string    `json:"path"`         // the ".ts.trash" file
	OriginalPath string    `json:"originalPath"` // where it goes on restore
	Title        string    `json:"title"`        // from .ts.meta, else the base name
	Size         int64     `json:"size"`         // bytes, all of its files
	Modified     time.Time `json:"modified"`     // the recording file's mtime
	// Kind is "recording" (x.ts.trash) or "video" (x.mp4.trash, Format says which).
	Kind   string `json:"kind"`
	Format string `json:"format,omitempty"`
}

// maxDepth bounds the walk (real trees are shallow).
const maxDepth = 8

// ListTrash finds every trashed recording below roots, newest first.
func ListTrash(fsys FS, roots []string) ([]TrashItem, error) {
	var out []TrashItem
	seen := map[string]bool{}
	var walk func(dir string, depth int) error
	walk = func(dir string, depth int) error {
		if depth > maxDepth || seen[dir] {
			return nil
		}
		seen[dir] = true
		entries, err := fsys.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			full := path.Join(dir, e.Name())
			switch {
			case e.IsDir(): // DirEntry of a symlink is never IsDir, so links aren't followed
				if err := walk(full, depth+1); err != nil && !errors.Is(err, fs.ErrPermission) {
					return err
				}
			case e.Type().IsRegular() && trashedMain(e.Name()) != "":
				item := trashItem(fsys, full)
				out = append(out, item)
			}
		}
		return nil
	}
	for _, r := range roots {
		if err := walk(path.Clean(r), 0); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Modified.After(out[j].Modified) })
	return out, nil
}

func trashItem(fsys FS, trashPath string) TrashItem {
	original := strings.TrimSuffix(trashPath, TrashSuffix)
	item := TrashItem{Path: trashPath, OriginalPath: original, Title: Base(original), Kind: "recording"}
	if fi, err := fsys.Lstat(trashPath); err == nil {
		item.Modified = fi.ModTime().UTC()
	}
	if IsVideoFile(original) {
		item.Kind, item.Format, item.Title = "video", VideoFormat(original), path.Base(original)
		if fi, err := fsys.Lstat(trashPath); err == nil {
			item.Size = fi.Size()
		}
		return item
	}
	if files, err := siblings(fsys, path.Dir(trashPath), Base(original), trashPath); err == nil {
		for _, f := range files {
			if fi, err := fsys.Lstat(f); err == nil {
				item.Size += fi.Size()
			}
		}
	}
	if title := MetaTitle(fsys, original); title != "" {
		item.Title = title
	}
	return item
}

// MetaTitle reads a recording's title from line 2 of its .ts.meta
// (ARCHITECTURE.md: line 1 service reference, line 2 title, …), or "".
func MetaTitle(fsys FS, tsPath string) string {
	data, err := fsys.ReadFile(tsPath + ".meta")
	if err != nil {
		return ""
	}
	lines := strings.SplitN(string(data), "\n", 3)
	if len(lines) < 2 {
		return ""
	}
	return strings.TrimSpace(lines[1])
}

// ErrNoMeta means a recording has no .ts.meta whose title could change.
var ErrNoMeta = errors.New("no_meta")

// ErrInvalidTitle means a title that can't go into .ts.meta: empty, too
// long or spanning lines (each line of the file is its own field).
var ErrInvalidTitle = errors.New("invalid_title")

// ValidTitle trims a title for .ts.meta and checks it.
func ValidTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" || utf8.RuneCountInString(title) > 200 || strings.ContainsAny(title, "\r\n") || !utf8.ValidString(title) {
		return "", ErrInvalidTitle
	}
	return title, nil
}

// SetMetaTitle replaces line 2 of a recording's .ts.meta — the title
// Enigma2's own movie list shows (ARCHITECTURE.md: line 1 service
// reference, line 2 title, line 3 description, line 4 time) — leaving every
// other line exactly as it was. Returns the previous content, for undoing.
func SetMetaTitle(fsys FS, tsPath, title string) ([]byte, error) {
	title, err := ValidTitle(title)
	if err != nil {
		return nil, err
	}
	// A regular file only: a .ts.meta that is a link to some other file
	// must not have that file's content copied into the recording folder.
	if fi, err := fsys.Lstat(tsPath + ".meta"); err != nil || !fi.Mode().IsRegular() {
		return nil, ErrNoMeta
	}
	old, err := fsys.ReadFile(tsPath + ".meta")
	if err != nil {
		return nil, ErrNoMeta
	}
	lines := strings.Split(string(old), "\n")
	if len(lines) < 2 {
		return nil, ErrNoMeta
	}
	lines[1] = title
	if err := fsys.WriteFile(tsPath+".meta", []byte(strings.Join(lines, "\n"))); err != nil {
		return nil, err
	}
	return old, nil
}

// Available reports whether the recording folders exist on this file system
// — i.e. whether DreamHub runs on the box itself. Off the box (development
// against a remote device) file operations are unavailable, not broken.
func Available(fsys FS, roots []string) bool {
	if fsys == nil || len(roots) == 0 {
		return false
	}
	for _, r := range roots {
		fi, err := fsys.Lstat(path.Clean(r))
		if err != nil || !fi.IsDir() {
			return false
		}
	}
	return true
}
