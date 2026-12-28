// Package releasecheck holds tests of the release tooling in scripts/ (no code of its own).
package releasecheck

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Q2 of docs/PLAN_TV_HOME_SHORTCUTS.md: the two source archives of the shipped libav build go to the release next to the packages,
// fetched against pinned checksums, shown by the DRY_RUN of scripts/publish-public.sh, never committed.

const scripts = "../../../scripts/"

func need(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		t.Skip(p + " is not in this tree (the public export leaves out the maintainer's scripts and documents)")
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPinsNameTheVersionsOfTheReadme(t *testing.T) {
	pins := read(t, scripts+"libav-sources.sha256")
	readme := read(t, "../../../frontend/public/libav/README.md")
	third := read(t, "../../../public/THIRD_PARTY.md")
	lines := strings.Split(strings.TrimSpace(pins), "\n")
	if len(lines) != 2 {
		t.Fatalf("two archives are pinned, got %d lines", len(lines))
	}
	for _, l := range lines {
		if !regexp.MustCompile(`^[0-9a-f]{64}  \S+$`).MatchString(l) {
			t.Errorf("not a sha256sum line: %q", l)
		}
	}
	for _, want := range []string{"ffmpeg-9.0.tar.xz", "libav.js-v6.10.9.0.tar.gz"} {
		if !strings.Contains(pins, want) {
			t.Errorf("%s is not pinned", want)
		}
	}
	for _, doc := range []string{readme, third} {
		if !strings.Contains(doc, "ffmpeg-9.0.tar.xz") || !strings.Contains(doc, "6.10.9.0") {
			t.Error("the libav notes and the pins name different versions")
		}
	}
	if !strings.Contains(third, "6.0.11") || !strings.Contains(third, "a0014542110d6078c3a1a7941fa1ddb3a2281f16") {
		t.Error("public/THIRD_PARTY.md does not give the Emscripten version of the shipped file")
	}
	if !strings.Contains(third, "SHA256") && !strings.Contains(third, "checksum") {
		t.Error("public/THIRD_PARTY.md does not say the archives come with checksums")
	}
}

func TestEmscriptenVersionIsTheOneInTheShippedFile(t *testing.T) {
	head := read(t, "../../../frontend/public/libav/libav-6.10.9.0-dreamhub.wasm.mjs")
	if i := strings.Index(head, "async function LibAVFactory"); i > 0 {
		head = head[:i]
	}
	if !strings.Contains(head, "emcc (Emscripten gcc/clang-like replacement + linker emulating GNU ld) 6.0.11 (a0014542110d6078c3a1a7941fa1ddb3a2281f16)") {
		t.Fatal("the header of the shipped file does not say what THIRD_PARTY.md says")
	}
}

func TestFetchChecksAgainstThePins(t *testing.T) {
	need(t, "sh", "curl", "sha256sum")
	dir := t.TempDir()
	good1, good2 := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.WriteFile(good1, []byte("ffmpeg"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(good2, []byte("libav"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := func(p string) string {
		out, err := exec.Command("sha256sum", p).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.Fields(string(out))[0]
	}
	pins := filepath.Join(dir, "pins")
	if err := os.WriteFile(pins, []byte(sum(good1)+"  ffmpeg-9.0.tar.xz\n"+sum(good2)+"  libav.js-v6.10.9.0.tar.gz\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(out, ffmpeg string) ([]byte, error) {
		c := exec.Command("sh", scripts+"fetch-libav-sources.sh", out)
		c.Env = append(os.Environ(), "LIBAV_PINS="+pins, "LIBAV_FFMPEG_URL=file://"+ffmpeg, "LIBAV_JS_URL=file://"+good2)
		return c.CombinedOutput()
	}
	out := filepath.Join(dir, "ok")
	if b, err := run(out, good1); err != nil {
		t.Fatalf("right files: %v %s", err, b)
	}
	for _, n := range []string{"ffmpeg-9.0.tar.xz", "libav.js-v6.10.9.0.tar.gz"} {
		if _, err := os.Stat(filepath.Join(out, n)); err != nil {
			t.Errorf("%s was not fetched", n)
		}
	}
	bad := filepath.Join(dir, "bad")
	if err := os.WriteFile(bad, []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
	out = filepath.Join(dir, "no")
	b, err := run(out, bad)
	if err == nil || !strings.Contains(string(b), "is not the pinned") {
		t.Fatalf("a changed archive passed: %v %s", err, b)
	}
	if left, _ := os.ReadDir(out); len(left) != 0 {
		t.Errorf("a failed fetch left %d files behind", len(left))
	}
}

func TestFetchWithoutPinsStopsBeforeDownloading(t *testing.T) {
	need(t, "sh", "curl")
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	c := exec.Command("sh", scripts+"fetch-libav-sources.sh", out)
	c.Env = append(os.Environ(), "LIBAV_PINS="+filepath.Join(dir, "missing"), "LIBAV_FFMPEG_URL=file:///nonexistent", "LIBAV_JS_URL=file:///nonexistent")
	b, err := c.CombinedOutput()
	if err == nil || !strings.Contains(string(b), "no pinned checksums") {
		t.Fatalf("a missing pin file passed: %v %s", err, b)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("the output folder was made although nothing could be checked")
	}
}

func TestAPinFileWithoutBothArchivesStopsBeforeDownloading(t *testing.T) {
	need(t, "sh", "curl", "awk")
	dir := t.TempDir()
	pins := filepath.Join(dir, "pins")
	if err := os.WriteFile(pins, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	c := exec.Command("sh", scripts+"fetch-libav-sources.sh", filepath.Join(dir, "out"))
	c.Env = append(os.Environ(), "LIBAV_PINS="+pins, "LIBAV_FFMPEG_URL=file:///nonexistent", "LIBAV_JS_URL=file:///nonexistent")
	b, err := c.CombinedOutput()
	if err == nil || !strings.Contains(string(b), "has no pinned checksum") {
		t.Fatalf("an empty pin file passed: %v %s", err, b)
	}
}

func TestPublishWithARelativeDistFolderStillFindsThePackages(t *testing.T) {
	need(t, "sh")
	if _, err := os.Stat(scripts + "publish-public.sh"); err != nil {
		t.Skip("publish-public.sh is not in this tree (the public export leaves it out)")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "pk"), 0o755); err != nil {
		t.Fatal(err)
	}
	// no packages in it: the script must say which folder it looked in (the absolute one), proving the path was resolved
	c := exec.Command("sh", filepath.Join(mustAbs(t, scripts), "publish-public.sh"), "9.9.9")
	c.Dir = dir
	c.Env = append(os.Environ(), "DIST_DIR=pk")
	b, err := c.CombinedOutput()
	if err == nil || !strings.Contains(string(b), filepath.Join(dir, "pk")+"/dreamhub_9.9.9_arm64.deb") {
		t.Fatalf("expected the absolute folder in the message, got %v %s", err, b)
	}
}

func mustAbs(t *testing.T, p string) string {
	t.Helper()
	a, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestListShowsTheArchivesWithoutTheNetwork(t *testing.T) {
	need(t, "sh", "awk")
	b, err := exec.Command("sh", scripts+"fetch-libav-sources.sh", "--list").CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, b)
	}
	for _, want := range []string{"ffmpeg-9.0.tar.xz  sha256 7f607a00", "libav.js-v6.10.9.0.tar.gz  sha256 3b640c35", "https://ffmpeg.org/releases/ffmpeg-9.0.tar.xz", "github.com/Yahweasel/libav.js/archive/refs/tags/v6.10.9.0.tar.gz"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("--list lacks %q:\n%s", want, b)
		}
	}
}

func TestPublishShowsAndAttachesTheArchives(t *testing.T) {
	s := read(t, scripts+"publish-public.sh")
	for _, want := range []string{`fetch-libav-sources.sh" --list`, `fetch-libav-sources.sh" "$WORK/libav-sources"`, `"$WORK/libav-sources"/*`,
		"env -u LIBAV_PINS -u LIBAV_FFMPEG_URL -u LIBAV_JS_URL", `DIST=$(cd "$DIST"`, `export DIST_DIR="$DIST"`} {
		if !strings.Contains(s, want) {
			t.Errorf("publish-public.sh does not contain %q", want)
		}
	}
	if strings.Count(s, "env -u LIBAV_PINS") < 2 {
		t.Error("the DRY_RUN listing and the real fetch must both ignore the overrides, or the listing shows what is not fetched")
	}
	if strings.Contains(s, "CONFIRM=") && strings.Index(s, `fetch-libav-sources.sh" "$WORK/libav-sources"`) < strings.Index(s, `[ "${CONFIRM:-}" = "$VERSION" ]`) {
		t.Error("the archives are fetched before the confirmation: a dry run must not touch the network")
	}
}

func TestTheArchivesAreNeverCommitted(t *testing.T) {
	need(t, "git")
	out, err := exec.Command("git", "ls-files", "--", "*.tar.xz", "*.tar.gz", "*.tgz").CombinedOutput()
	if err != nil {
		t.Skipf("no git checkout: %v", err)
	}
	if strings.TrimSpace(string(out)) != "" {
		t.Errorf("source archives are in git:\n%s", out)
	}
}
