package hubs

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// Resetting a logo must not lose the record of what to put back when a step
// fails (review finding F-003, 2026-12-06): the record stays, the answer is an
// error, and a retry finishes the job.

const restoreFile = "1_0_19_283D_3FB_1_C00000_0_0_0.png"

func logoSetup(t *testing.T) (set ActiveSet, target string) {
	t.Helper()
	dir := t.TempDir()
	logos := filepath.Join(dir, "logos")
	if err := os.Mkdir(logos, 0o755); err != nil {
		t.Fatal(err)
	}
	SetLogoDir(logos)
	t.Cleanup(func() { SetLogoDir("") })
	set = ActiveSet{Path: filepath.Join(dir, "picon")}
	if err := os.Mkdir(set.Path, 0o755); err != nil {
		t.Fatal(err)
	}
	return set, filepath.Join(set.Path, restoreFile)
}

func readFileT(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	return string(b)
}

func TestRestoreSets_PutsTheKeptOriginalBack(t *testing.T) {
	set, target := logoSetup(t)
	if err := os.WriteFile(target, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeIntoSet(set, "k", restoreFile, []byte("dreamhub")); err != nil {
		t.Fatal(err)
	}
	if got := readFileT(t, target); got != "dreamhub" {
		t.Fatalf("the written picture is in place, got %q", got)
	}
	if err := restoreSets("k"); err != nil {
		t.Fatal(err)
	}
	if got := readFileT(t, target); got != "original" {
		t.Errorf("the original must be back, got %q", got)
	}
	if _, err := os.Lstat(target + origSuffix); !os.IsNotExist(err) {
		t.Error("the kept copy is used up")
	}
	if len(loadApplied()["k"]) != 0 {
		t.Error("nothing left to remember")
	}
}

func TestRestoreSets_KeepsTheRecordWhenTheOriginalCannotBePutBackAndALaterTryWorks(t *testing.T) {
	set, target := logoSetup(t)
	if err := os.WriteFile(target, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeIntoSet(set, "k", restoreFile, []byte("dreamhub")); err != nil {
		t.Fatal(err)
	}
	// Something that cannot be renamed over sits where the picture is: a folder with a file in it.
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := restoreSets("k"); err == nil {
		t.Fatal("the failure must be reported, not answered as success")
	}
	if recs := loadApplied()["k"]; len(recs) != 1 || !recs[0].Orig {
		t.Fatalf("the record of what to put back must stay, got %+v", recs)
	}
	if got := readFileT(t, target+origSuffix); got != "original" {
		t.Fatalf("the kept original must stay where it is, got %q", got)
	}

	// The cause goes away: trying again finishes the job.
	if err := os.RemoveAll(target); err != nil {
		t.Fatal(err)
	}
	if err := restoreSets("k"); err != nil {
		t.Fatalf("the retry must work: %v", err)
	}
	if got := readFileT(t, target); got != "original" {
		t.Errorf("the original must be back after the retry, got %q", got)
	}
	if len(loadApplied()["k"]) != 0 {
		t.Error("nothing left to remember after the retry")
	}
}

func TestRestoreSets_RemovesThePictureWhenTheSetHadNone(t *testing.T) {
	set, target := logoSetup(t)
	if err := writeIntoSet(set, "k", restoreFile, []byte("dreamhub")); err != nil {
		t.Fatal(err)
	}
	if err := restoreSets("k"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Error("the set had no picture before: the written one goes")
	}
}

func TestRestoreSets_AKeptFileThatIsGoneDoesNotBlockForever(t *testing.T) {
	set, target := logoSetup(t)
	if err := os.WriteFile(target, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeIntoSet(set, "k", restoreFile, []byte("dreamhub")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(target + origSuffix); err != nil { // someone deleted the kept copy
		t.Fatal(err)
	}
	if err := restoreSets("k"); err != nil {
		t.Fatalf("nothing to bring back is not an error: %v", err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Error("the picture DreamHub wrote goes, the TV falls back to its own")
	}
	if len(loadApplied()["k"]) != 0 {
		t.Error("the record must not stay forever")
	}
}

func TestRestoreSets_OnlyDropsTheRecordsThatSucceeded(t *testing.T) {
	set, target := logoSetup(t)
	other := "1_0_1_1_1_1_C00000_0_0_0.png"
	for _, f := range []string{restoreFile, other} {
		if err := os.WriteFile(filepath.Join(set.Path, f), []byte("orig "+f), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := writeIntoSet(set, "k", f, []byte("dh "+f)); err != nil {
			t.Fatal(err)
		}
	}
	// the first file cannot be restored, the second can
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := restoreSets("k"); err == nil {
		t.Fatal("one step failed: the error must come back")
	}
	recs := loadApplied()["k"]
	if len(recs) != 1 || recs[0].File != restoreFile {
		t.Fatalf("only the failed step stays on record, got %+v", recs)
	}
	if got := readFileT(t, filepath.Join(set.Path, other)); got != "orig "+other {
		t.Errorf("the other file is restored, got %q", got)
	}
}

// F-028: a restore whose record cannot be saved leaves the kept copy, so a
// retry brings the original back instead of deleting it.
func TestRestoreSets_ARetryAfterAFailedRecordSaveKeepsTheOriginal(t *testing.T) {
	set, target := logoSetup(t)
	if err := os.WriteFile(target, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := writeIntoSet(set, "k", restoreFile, []byte("override")); err != nil {
		t.Fatal(err)
	}
	block := appliedPath() + ".tmp"
	if err := os.Mkdir(block, 0755); err != nil {
		t.Fatal(err)
	}
	if err := restoreSets("k"); err == nil {
		t.Fatal("expected the record save to fail")
	}
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
	if err := restoreSets("k"); err != nil {
		t.Fatal(err)
	}
	if got := readFileT(t, target); got != "original" {
		t.Fatalf("the original was lost: %q", got)
	}
	if _, err := os.Stat(target + origSuffix); !os.IsNotExist(err) {
		t.Fatalf("the kept copy should be gone once restored: %v", err)
	}
}

// F-032: when the record cannot be saved, the TV's file is not replaced and no
// kept copy is left lying beside it.
func TestWriteIntoSet_AFailedRecordSaveLeavesTheTVFileAlone(t *testing.T) {
	set, target := logoSetup(t)
	if err := os.WriteFile(target, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(appliedPath()+".tmp", 0755); err != nil {
		t.Fatal(err)
	}
	if err := writeIntoSet(set, "k", restoreFile, []byte("override")); err == nil {
		t.Fatal("expected the record save to fail")
	}
	if got := readFileT(t, target); got != "original" {
		t.Fatalf("the TV's file was changed: %q", got)
	}
	if _, err := os.Stat(target + origSuffix); !os.IsNotExist(err) {
		t.Fatalf("a kept copy was left behind: %v", err)
	}
}

// On the Merlin image a picon may itself be a link into a pool (seen on a Merlin image): DreamHub never replaces a link,
// wherever it points; the link and the pool stay as they were and nothing is kept or recorded.
func TestWriteIntoSet_NeverReplacesALink(t *testing.T) {
	for _, name := range []string{"into a pool", "to something that is no picture", "dangling"} {
		set, target := logoSetup(t)
		pool := filepath.Join(filepath.Dir(set.Path), "pool.png")
		switch name {
		case "into a pool":
			os.WriteFile(pool, testPNGBytes(t), 0o644)
		case "to something that is no picture":
			os.WriteFile(pool, []byte("a recording, maybe huge"), 0o644)
		}
		if err := os.Symlink(pool, target); err != nil {
			t.Fatal(err)
		}
		if err := writeIntoSet(set, "k", restoreFile, []byte("dreamhub")); err == nil {
			t.Fatalf("%s: a link was replaced", name)
		}
		if got, _ := os.Readlink(target); got != pool {
			t.Errorf("%s: the link changed: %q", name, got)
		}
		if _, err := os.Lstat(target + origSuffix); !os.IsNotExist(err) {
			t.Errorf("%s: something was copied", name)
		}
		if len(loadApplied()["k"]) != 0 {
			t.Errorf("%s: a record was kept", name)
		}
		os.Remove(target)
		os.Remove(pool)
	}
}

func TestWriteIntoSet_NeverReplacesAPipe(t *testing.T) {
	set, target := logoSetup(t)
	if err := syscall.Mkfifo(target, 0o644); err != nil {
		t.Skip("no pipes here")
	}
	if err := writeIntoSet(set, "k", restoreFile, []byte("dreamhub")); err == nil {
		t.Fatal("a pipe was replaced")
	}
	if fi, _ := os.Lstat(target); fi == nil || fi.Mode()&os.ModeNamedPipe == 0 {
		t.Error("the pipe is gone")
	}
}
