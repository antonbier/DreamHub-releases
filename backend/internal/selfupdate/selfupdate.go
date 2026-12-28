// Package selfupdate finds a newer DreamHub release and installs it from the
// web UI (ROADMAP, "Update notice and update with one click").
//
// Where a newer version comes from:
//   - the DreamHub apt feed, when the box has it in sources.list.d — only
//     that one feed's index is refreshed (apt-get update of a single list),
//     then apt-cache policy names the candidate;
//   - otherwise the latest release of the public repository on GitHub, with
//     the .deb's SHA-256 from GitHub's asset digest (or a SHA256SUMS asset).
//
// The install itself runs in its own systemd unit, never as a child of
// DreamHub: the package's prerm stops dreamhub.service,
// and systemd stops everything in the service's cgroup with it — an apt-get
// started by DreamHub would be killed half-way and leave dpkg broken. The
// unit writes its output and exit code to a log next to DreamHub's data, so
// the DreamHub that comes back up can tell how it went.
//
// The unit is written at run time into /run/systemd/system (it is gone after a
// reboot, like a transient one) and started with `systemctl start --no-block`.
// systemd-run would do the same in one call, but the reference box's image
// (OpenDreambox 2.6, systemd 232) does not ship it — found on the box,
// 2026-10-31.
package selfupdate

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Repo is the public repository the releases and the feed live in.
const Repo = "antonbier/DreamHub-releases"

// feedMarker identifies the DreamHub feed's line in a .list file.
const feedMarker = "DreamHub-releases/apt"

// Unit is the transient systemd unit an install runs in.
const Unit = "dreamhub-update"

// Source says where a release was found.
type Source string

const (
	SourceFeed   Source = "feed"
	SourceGitHub Source = "github"
)

// Release is a newer version than the one running.
type Release struct {
	Version string `json:"version"`
	Source  Source `json:"source"`
	// Page is the release's page (what's new).
	Page string `json:"page"`
	// Package is the package name: dreamhub, or dreamhub-server.
	Package string `json:"package"`
	// Notes are the release notes (Markdown, the CHANGELOG section, English);
	// empty when GitHub could not be asked.
	Notes string `json:"notes,omitempty"`

	// GitHub only: the .deb and its checksum.
	DebURL string `json:"-"`
	SHA256 string `json:"-"`
	Size   int64  `json:"size,omitempty"`
}

// Run is the last install: what it was asked to do and how it ended.
type Run struct {
	From      string    `json:"from"`
	To        string    `json:"to"`
	Source    Source    `json:"source"`
	StartedAt time.Time `json:"startedAt"`
	Finished  bool      `json:"finished"`
	OK        bool      `json:"ok"`
	// Output is the end of apt-get's / dpkg's output.
	Output string `json:"output,omitempty"`
	// PluginChanged: the TV plugin is new or changed; it loads at the next
	// enigma2 restart (the package's postinst says so in the output).
	PluginChanged bool `json:"pluginChanged,omitempty"`
}

// pluginChangedLine is what packaging/postinst prints when the TV plugin
// changed.
const pluginChangedLine = "the launcher plugin for the TV screen is new or changed"

// Updater checks for and installs a newer DreamHub.
type Updater interface {
	// Latest returns a release newer than current, or nil when there is none.
	Latest(ctx context.Context, current string) (*Release, error)
	// Start begins installing rel and returns once the install runs on its
	// own; DreamHub restarts in the course of it.
	Start(ctx context.Context, current string, rel Release) error
	// LastRun is the most recent install, nil when there was none.
	LastRun(ctx context.Context) (*Run, error)
}

var (
	// ErrUnavailable: no dpkg/systemctl here (a development machine).
	ErrUnavailable = errors.New("selfupdate: not available on this system")
	// ErrRunning: an install is already under way.
	ErrRunning = errors.New("selfupdate: an update is already running")
	// ErrChecksum: the download does not match the published checksum.
	ErrChecksum = errors.New("selfupdate: checksum mismatch")
	// ErrNotNewer: the installed version is already this one, or newer.
	ErrNotNewer = errors.New("selfupdate: the installed version is not older")
	// ErrNoAsset: the release carries no package for this system.
	ErrNoAsset = errors.New("selfupdate: no package for this system in the release")
	// ErrContainer: DreamHub runs as a container image (docs/archive/PLAN_UNRAID.md);
	// it only looks for a newer version, the host pulls the next image.
	ErrContainer = errors.New("selfupdate: updating is the container host's job")
)

// Exec is the real Updater.
type Exec struct {
	// Dir holds the download, run.json and update.log (DataDir/update).
	Dir string
	// SourcesDir is apt's sources.list.d (default /etc/apt/sources.list.d).
	SourcesDir string
	// UnitDir is where the update's unit is written (default
	// /run/systemd/system: volatile, root's, read by systemd).
	UnitDir string
	// APIBase is GitHub's API (default https://api.github.com; tests).
	APIBase string
	// HTTP is the client for GitHub (default: 30 s timeout, downloads 10 min).
	HTTP *http.Client
	// Command runs a program (default exec; tests).
	Command func(ctx context.Context, name string, args ...string) ([]byte, error)
	// Container: DreamHub runs as a container image. Latest only asks
	// GitHub whether a newer release is out (no dpkg, no apt, no package
	// asset), and Start refuses with ErrContainer.
	Container bool
}

var _ Updater = (*Exec)(nil)

func (e *Exec) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if e.Command != nil {
		return e.Command(ctx, name, args...)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive")
	out, err := cmd.CombinedOutput()
	if errors.Is(err, exec.ErrNotFound) {
		return out, ErrUnavailable
	}
	return out, err
}

func (e *Exec) client() *http.Client {
	if e.HTTP != nil {
		return e.HTTP
	}
	return &http.Client{Timeout: 10 * time.Minute}
}

// packageName is dreamhub-server on a server install, dreamhub on the box.
func (e *Exec) packageName(ctx context.Context) (string, error) {
	out, err := e.run(ctx, "dpkg-query", "-W", "-f", "${Status}", "dreamhub-server")
	if errors.Is(err, ErrUnavailable) {
		return "", err
	}
	if err == nil && strings.Contains(string(out), "install ok installed") {
		return "dreamhub-server", nil
	}
	return "dreamhub", nil
}

func (e *Exec) arch(ctx context.Context) (string, error) {
	out, err := e.run(ctx, "dpkg", "--print-architecture")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// feedList is the .list file in sources.list.d that names the DreamHub feed,
// "" when the box has none (or only a switched-off one, .list.off).
func (e *Exec) feedList() string {
	dir := e.SourcesDir
	if dir == "" {
		dir = "/etc/apt/sources.list.d"
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "*.list"))
	for _, m := range matches {
		b, err := os.ReadFile(m)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "deb ") && strings.Contains(line, feedMarker) {
				return filepath.Base(m)
			}
		}
	}
	return ""
}

func releasePage(version string) string {
	return "https://github.com/" + Repo + "/releases/tag/v" + version
}

func (e *Exec) Latest(ctx context.Context, current string) (*Release, error) {
	if e.Container {
		return e.containerLatest(ctx, current)
	}
	pkg, err := e.packageName(ctx)
	if err != nil {
		return nil, err
	}
	// Both sources, the newer wins (the feed on a tie): the release on GitHub
	// is made before the feed is published, and a feed that is stale or down
	// must not hide a release.
	var feedRel *Release
	var feedErr error
	if list := e.feedList(); list != "" {
		feedRel, feedErr = e.fromFeed(ctx, list, pkg, current)
	}
	ghRel, ghErr := e.fromGitHub(ctx, pkg, current)
	switch {
	case feedRel != nil && (ghRel == nil || !Newer(ghRel.Version, feedRel.Version)):
		return feedRel, nil
	case ghRel != nil:
		return ghRel, nil
	case feedErr != nil && ghErr != nil:
		return nil, fmt.Errorf("%v; %w", feedErr, ghErr)
	case ghErr != nil && e.feedList() == "":
		return nil, ghErr
	}
	// Nothing newer, and at least one source answered.
	return nil, nil
}

// containerLatest is the notice-only check of the container flavor: the
// newest published release, if newer than the running version. The image for
// it is pushed by the release workflow, so a release can be seen a little
// before "pull" finds it.
func (e *Exec) containerLatest(ctx context.Context, current string) (*Release, error) {
	gr, err := e.release(ctx, "latest")
	if err != nil {
		return nil, err
	}
	version := strings.TrimPrefix(gr.Tag, "v")
	if gr.Draft || gr.Pre || !ValidVersion(version) || !Newer(version, current) {
		return nil, nil
	}
	page := gr.Page
	if page == "" {
		page = releasePage(version)
	}
	return &Release{Version: version, Source: SourceGitHub, Page: page, Package: "dreamhub", Notes: notes(gr.Body)}, nil
}

func (e *Exec) fromFeed(ctx context.Context, list, pkg, current string) (*Release, error) {
	// Only this one feed: quick, and another feed being down does not matter.
	if out, err := e.run(ctx, "apt-get", "update", "-q",
		"-o", "Dir::Etc::sourcelist=sources.list.d/"+list,
		"-o", "Dir::Etc::sourceparts=-",
		"-o", "APT::Get::List-Cleanup=0"); err != nil {
		return nil, fmt.Errorf("apt-get update: %s", lastLines(out, 3))
	}
	out, err := e.run(ctx, "apt-cache", "policy", pkg)
	if err != nil {
		return nil, fmt.Errorf("apt-cache policy: %s", lastLines(out, 3))
	}
	cand := policyCandidate(out)
	if cand == "" || !Newer(cand, current) {
		return nil, nil
	}
	return &Release{Version: cand, Source: SourceFeed, Page: releasePage(cand), Package: pkg, Notes: e.notesFor(ctx, cand)}, nil
}

// notesFor reads a version's release notes from GitHub — best effort: the
// feed's update works without them.
func (e *Exec) notesFor(ctx context.Context, version string) string {
	gr, err := e.release(ctx, "tags/v"+version)
	if err != nil {
		return ""
	}
	return notes(gr.Body)
}

// maxNotes bounds the notes kept (a release's section is a few KB).
const maxNotes = 32 << 10

func notes(body string) string {
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	if len(body) > maxNotes {
		body = body[:maxNotes] + "\n…"
	}
	return body
}

// release reads one release from GitHub's API ("latest", "tags/v0.13.0").
func (e *Exec) release(ctx context.Context, which string) (*ghRelease, error) {
	base := e.APIBase
	if base == "" {
		base = "https://api.github.com"
	}
	resp, err := e.get(ctx, base+"/repos/"+Repo+"/releases/"+which, 30*time.Second)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var gr ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&gr); err != nil {
		return nil, fmt.Errorf("github: %w", err)
	}
	return &gr, nil
}

// policyCandidate reads "  Candidate: 0.13.0" from apt-cache policy.
func policyCandidate(out []byte) string {
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if v, ok := strings.CutPrefix(line, "Candidate:"); ok {
			v = strings.TrimSpace(v)
			if v == "(none)" {
				return ""
			}
			return v
		}
	}
	return ""
}

type ghAsset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}

type ghRelease struct {
	Tag    string    `json:"tag_name"`
	Body   string    `json:"body"`
	Page   string    `json:"html_url"`
	Draft  bool      `json:"draft"`
	Pre    bool      `json:"prerelease"`
	Assets []ghAsset `json:"assets"`
}

func (e *Exec) get(ctx context.Context, url string, timeout time.Duration) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header.Set("User-Agent", "DreamHub")
	resp, err := e.client().Do(req)
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	resp.Body = cancelOnClose{resp.Body, cancel}
	return resp, nil
}

type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c cancelOnClose) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}

func (e *Exec) fromGitHub(ctx context.Context, pkg, current string) (*Release, error) {
	gr, err := e.release(ctx, "latest")
	if err != nil {
		return nil, err
	}
	version := strings.TrimPrefix(gr.Tag, "v")
	if gr.Draft || gr.Pre || !ValidVersion(version) || !Newer(version, current) {
		return nil, nil
	}
	arch, err := e.arch(ctx)
	if err != nil {
		return nil, err
	}
	want := fmt.Sprintf("%s_%s_%s.deb", pkg, version, arch)
	var deb *ghAsset
	var sums *ghAsset
	for i := range gr.Assets {
		switch gr.Assets[i].Name {
		case want:
			deb = &gr.Assets[i]
		case "SHA256SUMS":
			sums = &gr.Assets[i]
		}
	}
	if deb == nil {
		return nil, fmt.Errorf("%w (%s)", ErrNoAsset, want)
	}
	sum, _ := strings.CutPrefix(deb.Digest, "sha256:")
	if sum == deb.Digest {
		sum = ""
	}
	if sum == "" && sums != nil {
		sum, _ = e.sumFrom(ctx, sums.URL, want)
	}
	if !shaRE.MatchString(sum) {
		return nil, fmt.Errorf("github: no checksum for %s", want)
	}
	page := gr.Page
	if page == "" {
		page = releasePage(version)
	}
	return &Release{Version: version, Source: SourceGitHub, Page: page, Package: pkg, Notes: notes(gr.Body), DebURL: deb.URL, SHA256: strings.ToLower(sum), Size: deb.Size}, nil
}

// sumFrom reads one file's checksum from a SHA256SUMS file.
func (e *Exec) sumFrom(ctx context.Context, url, name string) (string, error) {
	resp, err := e.get(ctx, url, 30*time.Second)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(io.LimitReader(resp.Body, 64<<10))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return f[0], nil
		}
	}
	return "", errors.New("not listed")
}

var (
	shaRE     = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
	versionRE = regexp.MustCompile(`^[0-9][0-9A-Za-z.+~-]{0,63}$`)
	// The files the install script names live under Dir; refuse anything
	// that would need quoting in a shell.
	safePathRE = regexp.MustCompile(`^[A-Za-z0-9/._+-]+$`)
)

// ValidVersion: a Debian version without anything a shell could read.
func ValidVersion(v string) bool { return versionRE.MatchString(v) }

// maxDeb bounds the download (the package is about 30 MB).
const maxDeb = 200 << 20

func (e *Exec) download(ctx context.Context, rel Release) (string, error) {
	name := filepath.Base(rel.DebURL)
	if !strings.HasSuffix(name, ".deb") || !safePathRE.MatchString(name) {
		return "", fmt.Errorf("selfupdate: unexpected file name %q", name)
	}
	path := filepath.Join(e.Dir, name)
	resp, err := e.get(ctx, rel.DebURL, 10*time.Minute)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	tmp := path + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxDeb+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxDeb {
		err = errors.New("selfupdate: download too large")
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != rel.SHA256 {
		err = ErrChecksum
	}
	if err != nil {
		os.Remove(tmp)
		return "", err
	}
	return path, os.Rename(tmp, path)
}

func (e *Exec) logPath() string { return filepath.Join(e.Dir, "update.log") }
func (e *Exec) runPath() string { return filepath.Join(e.Dir, "run.json") }

func (e *Exec) running(ctx context.Context) bool {
	out, _ := e.run(ctx, "systemctl", "is-active", Unit+".service")
	s := strings.TrimSpace(string(out))
	return s == "active" || s == "activating"
}

func (e *Exec) Start(ctx context.Context, current string, rel Release) error {
	if e.Container {
		return ErrContainer
	}
	if !ValidVersion(rel.Version) || (rel.Package != "dreamhub" && rel.Package != "dreamhub-server") {
		return errors.New("selfupdate: invalid release")
	}
	if e.running(ctx) {
		return ErrRunning
	}
	// The plan may be minutes old: never install over a version that is the
	// same or newer by now (another tab, apt by hand) — dpkg -i would downgrade.
	if out, err := e.run(ctx, "dpkg-query", "-W", "-f", "${Version}", rel.Package); err == nil {
		if v := strings.TrimSpace(string(out)); v != "" && !Newer(rel.Version, v) {
			return ErrNotNewer
		}
	}
	if err := os.MkdirAll(e.Dir, 0o700); err != nil {
		return err
	}
	if !safePathRE.MatchString(e.Dir) {
		return fmt.Errorf("selfupdate: unexpected data folder %q", e.Dir)
	}
	// Old downloads go; the new one is all that is needed.
	if old, _ := filepath.Glob(filepath.Join(e.Dir, "*.deb")); len(old) > 0 {
		for _, f := range old {
			os.Remove(f)
		}
	}
	var install string
	aptOpts := "-y -q -o Dpkg::Options::=--force-confold -o Dpkg::Use-Pty=0"
	switch rel.Source {
	case SourceFeed:
		install = "apt-get " + aptOpts + " install --only-upgrade " + rel.Package
	case SourceGitHub:
		deb, err := e.download(ctx, rel)
		if err != nil {
			return err
		}
		// What one would type by hand: dpkg -i, and apt fetches what the new
		// version needs on top (ffmpeg, …) if dpkg stopped for it.
		install = "dpkg --force-confold -i " + deb + " || apt-get " + aptOpts + " -f install"
	default:
		return errors.New("selfupdate: unknown source")
	}
	b, _ := json.Marshal(Run{From: current, To: rel.Version, Source: rel.Source, StartedAt: time.Now().UTC()})
	if err := os.WriteFile(e.runPath(), b, 0o600); err != nil {
		return err
	}
	log := e.logPath()
	os.Remove(log)
	scriptPath := filepath.Join(e.Dir, "update.sh")
	script := "#!/bin/sh\nexport LC_ALL=C DEBIAN_FRONTEND=noninteractive\n{ " + install + "; } > " + log + " 2>&1\necho \"exit=$?\" >> " + log + "\n"
	unitDir := e.UnitDir
	if unitDir == "" {
		unitDir = "/run/systemd/system"
	}
	unit := "[Unit]\nDescription=DreamHub update\n\n[Service]\nType=oneshot\nTimeoutStartSec=30min\nExecStart=/bin/sh " + scriptPath + "\n"
	fail := func(err error) error {
		// It never started: no "run" to report on.
		os.Remove(e.runPath())
		return err
	}
	if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
		return fail(err)
	}
	if err := os.MkdirAll(unitDir, 0o755); err != nil {
		return fail(err)
	}
	if err := os.WriteFile(filepath.Join(unitDir, Unit+".service"), []byte(unit), 0o644); err != nil {
		return fail(err)
	}
	// A unit left over from a failed run would block the name.
	_, _ = e.run(ctx, "systemctl", "reset-failed", Unit+".service")
	if out, err := e.run(ctx, "systemctl", "daemon-reload"); err != nil {
		if errors.Is(err, ErrUnavailable) {
			return fail(err)
		}
		return fail(fmt.Errorf("systemctl daemon-reload: %s", lastLines(out, 3)))
	}
	if out, err := e.run(ctx, "systemctl", "start", "--no-block", Unit+".service"); err != nil {
		return fail(fmt.Errorf("systemctl start: %s", lastLines(out, 3)))
	}
	return nil
}

func (e *Exec) LastRun(ctx context.Context) (*Run, error) {
	b, err := os.ReadFile(e.runPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r Run
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	log, _ := os.ReadFile(e.logPath())
	if code, ok := exitCode(log); ok {
		r.Finished, r.OK = true, code == 0
	} else if !e.running(ctx) && time.Since(r.StartedAt) > time.Minute {
		// Stopped without writing its end (the box lost power, the unit was killed).
		r.Finished = true
	}
	r.Output = lastLines(log, 15)
	r.PluginChanged = bytes.Contains(log, []byte(pluginChangedLine))
	return &r, nil
}

// exitCode reads the "exit=N" line the install script ends its log with.
func exitCode(log []byte) (int, bool) {
	lines := strings.Split(strings.TrimSpace(string(log)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(strings.TrimSpace(lines[i]), "exit="); ok {
			n, err := strconv.Atoi(v)
			return n, err == nil
		}
	}
	return 0, false
}

func lastLines(out []byte, n int) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// Newer reports whether version a is newer than b: dot- and dash-separated
// parts, numbers compared as numbers ("0.12.10" > "0.12.9"), a "~" suffix
// before the release it leads to, as in Debian.
func Newer(a, b string) bool { return compare(a, b) > 0 }

func compare(a, b string) int {
	if a == b {
		return 0
	}
	at, bt := tilde(a), tilde(b)
	pa, pb := split(at.base), split(bt.base)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y string
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if c := comparePart(x, y); c != 0 {
			return c
		}
	}
	switch {
	case at.pre == bt.pre:
		return 0
	case at.pre == "":
		return 1
	case bt.pre == "":
		return -1
	}
	return comparePre(at.pre, bt.pre)
}

// comparePre compares "rc2" and "rc10" the way Debian does: runs of digits as
// numbers, the rest as text.
func comparePre(a, b string) int {
	ta, tb := runs(a), runs(b)
	for i := 0; i < len(ta) || i < len(tb); i++ {
		var x, y string
		if i < len(ta) {
			x = ta[i]
		}
		if i < len(tb) {
			y = tb[i]
		}
		if c := comparePart(x, y); c != 0 {
			return c
		}
	}
	return 0
}

// runs splits "rc10" into "rc", "10".
func runs(v string) []string {
	var out []string
	start := 0
	for i := 1; i <= len(v); i++ {
		if i == len(v) || (v[i] >= '0' && v[i] <= '9') != (v[i-1] >= '0' && v[i-1] <= '9') {
			out = append(out, v[start:i])
			start = i
		}
	}
	return out
}

type tilded struct{ base, pre string }

func tilde(v string) tilded {
	base, pre, _ := strings.Cut(v, "~")
	return tilded{base, pre}
}

func split(v string) []string {
	return strings.FieldsFunc(v, func(r rune) bool { return r == '.' || r == '-' || r == '+' })
}

func comparePart(x, y string) int {
	nx, ex := strconv.Atoi(x)
	ny, ey := strconv.Atoi(y)
	switch {
	case ex == nil && ey == nil:
		return cmpInt(nx, ny)
	case x == "":
		return -1
	case y == "":
		return 1
	}
	return strings.Compare(x, y)
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
