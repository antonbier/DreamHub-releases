package hubs

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// The Merlin image keeps its picons in /data/picon, a symbolic link to a folder, and many picon packs make every logo
// file a link into one pool (reported by a user, not seen on our box). A link is followed only when it ends
// at a real PNG of at most 1 MB inside the picon folder or under one of PiconLinkRoots.

func writeTestPNG(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, testPNGBytes(t), 0o644); err != nil {
		t.Fatal(err)
	}
}

func testPNGBytes(t *testing.T) []byte {
	t.Helper()
	// a 1x1 PNG
	return []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0, 0x1f, 0x15, 0xc4, 0x89,
		0, 0, 0, 0x0d, 'I', 'D', 'A', 'T', 0x78, 0x9c, 0x63, 0xf8, 0xcf, 0xc0, 0xf0, 0x1f, 0, 5, 0, 1, 0xff, 0x89, 0x99, 0x3d, 0x1d, 0, 0, 0, 0, 'I', 'E', 'N', 'D', 0xae, 0x42, 0x60, 0x82}
}

const testRef = "1:0:19:2B7A:3F3:1:C00000:0:0:0:"

// the roots as production has them, before any test replaces them
var productionLinkRoots = slices.Clone(PiconLinkRoots)

func withLinkRoots(t *testing.T, roots ...string) {
	t.Helper()
	old := PiconLinkRoots
	PiconLinkRoots = roots
	t.Cleanup(func() { PiconLinkRoots = old })
}

func TestPicon_ASymlinkedPiconFolderIsRead(t *testing.T) {
	withLinkRoots(t)
	base := t.TempDir()
	real := filepath.Join(base, "picon_220x132")
	writeTestPNG(t, filepath.Join(real, "1_0_19_2B7A_3F3_1_C00000_0_0_0.png"))
	link := filepath.Join(base, "picon")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if _, ok := readPiconIn([]string{link}, testRef, "x"); !ok {
		t.Fatal("a picon folder that is a link was not read")
	}
	if !hasPiconIn([]string{link}, testRef, "x") {
		t.Fatal("a picon folder that is a link was not counted")
	}
}

func TestPicon_ASymlinkedFileInsideTheFolderIsRead(t *testing.T) {
	withLinkRoots(t)
	dir := t.TempDir()
	writeTestPNG(t, filepath.Join(dir, "pool", "abc.png"))
	if err := os.Symlink(filepath.Join(dir, "pool", "abc.png"), filepath.Join(dir, "1_0_19_2B7A_3F3_1_C00000_0_0_0.png")); err != nil {
		t.Fatal(err)
	}
	if _, ok := readPiconIn([]string{dir}, testRef, "x"); !ok {
		t.Fatal("a picon that is a link into its own folder was not read")
	}
	if !hasPiconIn([]string{dir}, testRef, "x") {
		t.Fatal("not counted")
	}
}

func TestPicon_ARelativeLinkIntoAllowedRootIsRead(t *testing.T) {
	root := t.TempDir()
	withLinkRoots(t, root)
	writeTestPNG(t, filepath.Join(root, "pool", "abc.png"))
	dir := t.TempDir()
	rel, err := filepath.Rel(dir, filepath.Join(root, "pool", "abc.png")) // a really relative target, with .. segments
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(rel, filepath.Join(dir, "daserstehd.png")); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.Readlink(filepath.Join(dir, "daserstehd.png")); filepath.IsAbs(got) || !strings.Contains(got, "..") {
		t.Fatalf("the link is not relative: %q", got)
	}
	if _, ok := readPiconIn([]string{dir}, "", "Das Erste HD"); !ok {
		t.Fatal("a link into an allowed root was refused")
	}
}

func TestPicon_ALinkOutsideEveryAllowedPlaceIsRefused(t *testing.T) {
	withLinkRoots(t)
	outside := t.TempDir()
	writeTestPNG(t, filepath.Join(outside, "secret.png"))
	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(outside, "secret.png"), filepath.Join(dir, "daserstehd.png")); err != nil {
		t.Fatal(err)
	}
	if _, ok := readPiconIn([]string{dir}, "", "Das Erste HD"); ok {
		t.Fatal("a link out of the picon folder was followed")
	}
	if hasPiconIn([]string{dir}, "", "Das Erste HD") {
		t.Fatal("a link out of the picon folder was counted")
	}
	if _, ok := readPicon([]string{dir}, "", "Das Erste HD"); ok {
		t.Fatal("readPicon followed it")
	}
}

func TestPicon_ALinkThroughParentSegmentsIsResolvedBeforeTheCheck(t *testing.T) {
	root := t.TempDir()
	withLinkRoots(t, filepath.Join(root, "allowed"))
	writeTestPNG(t, filepath.Join(root, "secret", "s.png"))
	if err := os.MkdirAll(filepath.Join(root, "allowed"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	// textually under "allowed", really in "secret"
	target := root + "/allowed/../secret/s.png" // the .. stays in the link (filepath.Join would remove it)
	if err := os.Symlink(target, filepath.Join(dir, "daserstehd.png")); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.Readlink(filepath.Join(dir, "daserstehd.png")); got != target {
		t.Fatalf("the link lost its ..: %q", got)
	}
	if _, ok := readPiconIn([]string{dir}, "", "Das Erste HD"); ok {
		t.Fatal("a .. in the link let it out")
	}
}

func TestPicon_ADanglingLinkAndALoopAreSkipped(t *testing.T) {
	root := t.TempDir()
	withLinkRoots(t, root)
	dir := t.TempDir()
	os.Symlink(filepath.Join(root, "gone.png"), filepath.Join(dir, "daserstehd.png"))
	os.Symlink(filepath.Join(dir, "zdf.png"), filepath.Join(dir, "zdf.png"))
	if _, ok := readPiconIn([]string{dir}, "", "Das Erste HD"); ok {
		t.Fatal("a dangling link was read")
	}
	if _, ok := readPiconIn([]string{dir}, "", "ZDF"); ok {
		t.Fatal("a loop was read")
	}
	if hasPiconIn([]string{dir}, "", "Das Erste HD") || hasPiconIn([]string{dir}, "", "ZDF") {
		t.Fatal("counted")
	}
}

func TestPicon_ALinkToANonPNGOrABigFileOrAFolderIsRefused(t *testing.T) {
	root := t.TempDir()
	withLinkRoots(t, root)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(root, "text.png"), []byte("not a png at all"), 0o644)
	os.Symlink(filepath.Join(root, "text.png"), filepath.Join(dir, "text.png"))
	big := append(testPNGBytes(t), make([]byte, 1<<20)...)
	os.WriteFile(filepath.Join(root, "big.png"), big, 0o644)
	os.Symlink(filepath.Join(root, "big.png"), filepath.Join(dir, "big.png"))
	os.Mkdir(filepath.Join(root, "folder.png"), 0o755)
	os.Symlink(filepath.Join(root, "folder.png"), filepath.Join(dir, "folder.png"))
	for _, n := range []string{"text", "big", "folder"} {
		if _, ok := readPiconIn([]string{dir}, "", n); ok {
			t.Fatalf("%s was read", n)
		}
	}
	if hasPiconIn([]string{dir}, "", "folder") {
		t.Fatal("a link to a folder was counted")
	}
}

func TestPicon_APlainFileStillWorksAndTheLinkRootsAreTheBoxPlaces(t *testing.T) {
	dir := t.TempDir()
	writeTestPNG(t, filepath.Join(dir, "daserstehd.png"))
	if _, ok := readPiconIn([]string{dir}, "", "Das Erste HD"); !ok {
		t.Fatal("a plain file was refused")
	}
	if got := DefaultPiconDirs; !slices.Contains(got, "/data/picon") {
		t.Fatalf("/data/picon is not searched: %v", got)
	}
	if !slices.Equal(productionLinkRoots, []string{"/data", "/usr/share/enigma2", "/media"}) {
		t.Fatalf("roots: %v", productionLinkRoots)
	}
}

func TestPicon_ALinkedFileMustBeAPNGNotJustStartLikeOne(t *testing.T) {
	root := t.TempDir()
	withLinkRoots(t, root)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(root, "sig.png"), append([]byte("\x89PNG\r\n\x1a\n"), []byte("this is no image")...), 0o644)
	os.Symlink(filepath.Join(root, "sig.png"), filepath.Join(dir, "sig.png"))
	os.WriteFile(filepath.Join(root, "text.png"), []byte("a text file that a pack made by mistake"), 0o644)
	os.Symlink(filepath.Join(root, "text.png"), filepath.Join(dir, "text.png"))
	if _, ok := readPiconIn([]string{dir}, "", "sig"); ok {
		t.Fatal("a signature followed by rubbish was served as a PNG")
	}
	if hasPiconIn([]string{dir}, "", "text") {
		t.Fatal("a text file counted as a logo")
	}
	if _, ok := readPiconIn([]string{dir}, "", "text"); ok {
		t.Fatal("a text file was served")
	}
}

func TestPicon_ALinkToAPipeNeverBlocks(t *testing.T) {
	root := t.TempDir()
	withLinkRoots(t, root)
	if err := syscall.Mkfifo(filepath.Join(root, "pipe.png"), 0o644); err != nil {
		t.Skip("no pipes here")
	}
	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(root, "pipe.png"), filepath.Join(dir, "pipe.png")); err != nil {
		t.Fatal(err)
	}
	// a plain candidate that is a pipe (never opened: not a regular file)
	if err := syscall.Mkfifo(filepath.Join(dir, "plain.png"), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() {
		_, ok := readPiconIn([]string{dir}, "", "pipe")
		_, ok2 := readPiconIn([]string{dir}, "", "plain")
		done <- ok || ok2 || hasPiconIn([]string{dir}, "", "pipe") || hasPiconIn([]string{dir}, "", "plain")
	}()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("a pipe was taken for a picon")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("a link to a pipe held the request")
	}
}

func TestPicon_TheSelfTestUsesTheSameRule(t *testing.T) {
	withLinkRoots(t)
	outside := t.TempDir()
	writeTestPNG(t, filepath.Join(outside, "o.png"))
	dir := t.TempDir()
	os.Symlink(filepath.Join(outside, "o.png"), filepath.Join(dir, "daserstehd.png"))
	writeTestPNG(t, filepath.Join(dir, "pool", "p.png"))
	os.Symlink(filepath.Join(dir, "pool", "p.png"), filepath.Join(dir, "zdf.png"))
	found, tried := matchPicons([]string{dir}, []webcontrol.Service{{ServiceName: "Das Erste HD"}, {ServiceName: "ZDF"}}, 30)
	if tried != 2 || found != 1 {
		t.Fatalf("found %d of %d, want 1 of 2 (the link out of the folder does not count)", found, tried)
	}
}

func TestPicon_AFolderThatIsALinkStillServesItsOwnFiles(t *testing.T) {
	withLinkRoots(t)
	base := t.TempDir()
	writeTestPNG(t, filepath.Join(base, "real", "daserstehd.png"))
	if err := os.Symlink(filepath.Join(base, "real"), filepath.Join(base, "picon")); err != nil {
		t.Fatal(err)
	}
	if _, ok := readPiconIn([]string{filepath.Join(base, "picon")}, "", "Das Erste HD"); !ok {
		t.Fatal("a configured folder that is a link was refused")
	}
}

func TestPicon_TheChosenSetWinsEvenWhenItIsAPoolOfItsOwn(t *testing.T) {
	withLinkRoots(t)
	pool, flat := t.TempDir(), filepath.Join(t.TempDir(), "picon") // /data/piconpool/<sets> and /data/picon (itself the set)
	setA := filepath.Join(pool, "SetA")
	writeTestPNG(t, filepath.Join(setA, "daserstehd.png"))
	writeTestPNG(t, filepath.Join(flat, "daserstehd.png"))
	SetPreferredPiconSet("picon")
	t.Cleanup(func() { SetPreferredPiconSet("") })
	got := piconSearchDirs([]string{pool, flat})
	if got[0] != flat {
		t.Fatalf("the chosen set is not first: %v", got)
	}
}

func TestPicon_TheChosenSetWinsWithItsNameEvenAgainstAnExactReferenceElsewhere(t *testing.T) {
	withLinkRoots(t)
	pool, flat := t.TempDir(), t.TempDir()
	flat = filepath.Join(flat, "picon")
	writeTestPNG(t, filepath.Join(pool, "SetA", "1_0_19_2B7A_3F3_1_C00000_0_0_0.png"))
	chosen := append(testPNGBytes(t), 0) // the same picture with a byte more: tells the two files apart
	if err := os.MkdirAll(flat, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(flat, "daserstehd.png"), chosen, 0o644); err != nil {
		t.Fatal(err)
	}
	SetPreferredPiconSet("picon")
	t.Cleanup(func() { SetPreferredPiconSet("") })
	got, ok := readPicon([]string{pool, flat}, testRef, "Das Erste HD")
	if !ok || len(got) != len(chosen) {
		t.Fatalf("the chosen set did not win: ok=%v len=%d", ok, len(got))
	}
	SetPreferredPiconSet("")
	got, ok = readPicon([]string{pool, flat}, testRef, "Das Erste HD")
	if !ok || len(got) == len(chosen) {
		t.Fatalf("without a choice the exact reference keeps winning: ok=%v len=%d", ok, len(got))
	}
}

func TestPicon_ATruncatedLinkedPNGIsNotServedAndTheNextCandidateIsTried(t *testing.T) {
	root := t.TempDir()
	withLinkRoots(t, root)
	cut := testPNGBytes(t)[:33] // the signature and the header chunk only
	os.WriteFile(filepath.Join(root, "cut.png"), cut, 0o644)
	first, second := t.TempDir(), t.TempDir()
	os.Symlink(filepath.Join(root, "cut.png"), filepath.Join(first, "daserstehd.png"))
	writeTestPNG(t, filepath.Join(second, "daserstehd.png"))
	b, ok := readPiconIn([]string{first, second}, "", "Das Erste HD")
	if !ok || len(b) != len(testPNGBytes(t)) {
		t.Fatalf("the broken picture was served: ok=%v len=%d", ok, len(b))
	}
}

func TestPicon_CountingAndServingAgreeAboutALinkedPicture(t *testing.T) {
	root := t.TempDir()
	withLinkRoots(t, root)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(root, "cut.png"), testPNGBytes(t)[:33], 0o644)
	os.Symlink(filepath.Join(root, "cut.png"), filepath.Join(dir, "daserstehd.png"))
	writeTestPNG(t, filepath.Join(root, "ok.png"))
	os.Symlink(filepath.Join(root, "ok.png"), filepath.Join(dir, "zdf.png"))
	for name, want := range map[string]bool{"Das Erste HD": false, "ZDF": true} {
		_, served := readPiconIn([]string{dir}, "", name)
		if counted := hasPiconIn([]string{dir}, "", name); counted != want || served != want {
			t.Errorf("%s: counted %v, served %v, want %v", name, counted, served, want)
		}
	}
}

func TestPicon_AChangedFileIsJudgedByItsBytesNotByAnEarlierVerdict(t *testing.T) {
	root := t.TempDir()
	withLinkRoots(t, root)
	dir := t.TempDir()
	good := filepath.Join(root, "x.png")
	writeTestPNG(t, good)
	os.Symlink(good, filepath.Join(dir, "zdf.png"))
	if _, ok := readPiconIn([]string{dir}, "", "ZDF"); !ok {
		t.Fatal("the good picture was refused")
	}
	bad := testPNGBytes(t)
	bad[len(bad)-20] ^= 0xff // same length, one byte of the data changed
	os.WriteFile(good, bad, 0o644)
	st, _ := os.Stat(good)
	os.Chtimes(good, st.ModTime(), st.ModTime())
	if _, ok := readPiconIn([]string{dir}, "", "ZDF"); ok && !hasPiconIn([]string{dir}, "", "ZDF") {
		t.Fatal("serving and counting disagree")
	}
}
