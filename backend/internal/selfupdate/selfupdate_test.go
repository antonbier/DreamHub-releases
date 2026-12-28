package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"0.12.2", "0.12.1", true},
		{"0.12.10", "0.12.9", true},
		{"0.13.0", "0.12.10", true},
		{"0.12.1", "0.12.1", false},
		{"0.12.0", "0.12.1", false},
		{"1.0.0", "0.99.99", true},
		{"0.13.0~rc1", "0.12.1", true},
		{"0.13.0", "0.13.0~rc1", true},
		{"0.13.0~rc1", "0.13.0", false},
		{"0.13.0~rc10", "0.13.0~rc2", true},
		{"0.13.0~rc2", "0.13.0~rc10", false},
	}
	for _, c := range cases {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestPolicyCandidate(t *testing.T) {
	out := []byte("dreamhub:\n  Installed: 0.12.1\n  Candidate: 0.13.0\n  Version table:\n")
	if got := policyCandidate(out); got != "0.13.0" {
		t.Fatalf("candidate = %q", got)
	}
	if got := policyCandidate([]byte("dreamhub:\n  Installed: (none)\n  Candidate: (none)\n")); got != "" {
		t.Fatalf("none = %q", got)
	}
}

// fake answers the commands the updater runs.
type fake struct {
	calls   [][]string
	policy  string
	active  bool
	server  bool
	runFail bool
	// installed is the version dpkg-query reports (default 0.12.1).
	installed string
}

func (f *fake) run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	switch name {
	case "dpkg-query":
		if len(args) > 2 && args[2] == "${Version}" {
			return []byte(f.installed), nil
		}
		if f.server {
			return []byte("install ok installed"), nil
		}
		return nil, errors.New("not installed")
	case "dpkg":
		return []byte("arm64\n"), nil
	case "apt-get":
		return []byte("Hit:1 feed\n"), nil
	case "apt-cache":
		return []byte(f.policy), nil
	case "systemctl":
		if len(args) > 0 && args[0] == "start" && f.runFail {
			return []byte("Failed to start dreamhub-update.service"), errors.New("exit 1")
		}
		if len(args) > 0 && args[0] == "is-active" {
			if f.active {
				return []byte("active\n"), nil
			}
			return []byte("inactive\n"), errors.New("exit 3")
		}
		return nil, nil
	}
	return nil, fmt.Errorf("unexpected %s", name)
}

func (f *fake) called(name string) []string {
	for _, c := range f.calls {
		if c[0] == name {
			return c
		}
	}
	return nil
}

// started returns the `systemctl start …` call, nil when there was none.
func (f *fake) started() []string {
	for _, c := range f.calls {
		if c[0] == "systemctl" && len(c) > 1 && c[1] == "start" {
			return c
		}
	}
	return nil
}

func TestLatestFromFeed(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "dreamhub.list"), []byte("deb [trusted=yes] https://antonbier.github.io/DreamHub-releases/apt/arm64 ./\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "other.list"), []byte("deb http://example.org ./\n"), 0o644)
	f := &fake{policy: "dreamhub:\n  Installed: 0.12.1\n  Candidate: 0.13.0\n"}
	e := &Exec{SourcesDir: dir, Command: f.run, APIBase: "http://127.0.0.1:1"}
	rel, err := e.Latest(context.Background(), "0.12.1")
	if err != nil || rel == nil {
		t.Fatalf("Latest = %v, %v", rel, err)
	}
	if rel.Version != "0.13.0" || rel.Source != SourceFeed || rel.Package != "dreamhub" {
		t.Fatalf("release = %+v", rel)
	}
	upd := strings.Join(f.called("apt-get"), " ")
	if !strings.Contains(upd, "Dir::Etc::sourcelist=sources.list.d/dreamhub.list") || !strings.Contains(upd, "Dir::Etc::sourceparts=-") {
		t.Fatalf("apt-get update refreshed more than the feed: %s", upd)
	}

	f.policy = "dreamhub:\n  Installed: 0.13.0\n  Candidate: 0.13.0\n"
	if rel, err := e.Latest(context.Background(), "0.13.0"); err != nil || rel != nil {
		t.Fatalf("up to date: %v, %v", rel, err)
	}
}

func ghServer(t *testing.T, tag, assetName string, body []byte, digest string) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/" + Repo + "/releases/latest":
			fmt.Fprintf(w, `{"tag_name":%q,"html_url":"https://example.org/rel","body":"### Fixed\r\n\r\n- Live TV","assets":[{"name":%q,"browser_download_url":%q,"size":%d,"digest":%q}]}`,
				tag, assetName, srv.URL+"/dl/"+assetName, len(body), digest)
		case "/dl/" + assetName:
			w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestLatestFromGitHubAndStart(t *testing.T) {
	deb := []byte("not really a deb")
	sum := sha256.Sum256(deb)
	srv := ghServer(t, "v0.13.0", "dreamhub_0.13.0_arm64.deb", deb, "sha256:"+hex.EncodeToString(sum[:]))
	f := &fake{}
	data := t.TempDir()
	e := &Exec{Dir: filepath.Join(data, "update"), UnitDir: t.TempDir(), SourcesDir: t.TempDir(), Command: f.run, APIBase: srv.URL}
	ctx := context.Background()
	rel, err := e.Latest(ctx, "0.12.1")
	if err != nil || rel == nil || rel.Source != SourceGitHub || rel.Version != "0.13.0" || rel.Notes != "### Fixed\n\n- Live TV" {
		t.Fatalf("Latest = %+v, %v", rel, err)
	}
	if err := e.Start(ctx, "0.12.1", *rel); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(e.Dir, "dreamhub_0.13.0_arm64.deb"))
	if err != nil || string(got) != string(deb) {
		t.Fatalf("download = %q, %v", got, err)
	}
	start := f.started()
	if start == nil || start[len(start)-1] != Unit+".service" || !slices.Contains(start, "--no-block") {
		t.Fatalf("not started in its own unit: %v", start)
	}
	unit, _ := os.ReadFile(filepath.Join(e.UnitDir, Unit+".service"))
	if !strings.Contains(string(unit), "Type=oneshot") || !strings.Contains(string(unit), "ExecStart=/bin/sh "+e.Dir+"/update.sh") {
		t.Fatalf("unit = %s", unit)
	}
	script, _ := os.ReadFile(filepath.Join(e.Dir, "update.sh"))
	if !strings.Contains(string(script), "dpkg --force-confold -i "+e.Dir+"/dreamhub_0.13.0_arm64.deb") || !strings.Contains(string(script), `echo "exit=$?"`) {
		t.Fatalf("script = %s", script)
	}

	// Running: no end line yet, the unit is active.
	f.active = true
	r, err := e.LastRun(ctx)
	if err != nil || r == nil || r.Finished || r.From != "0.12.1" || r.To != "0.13.0" {
		t.Fatalf("running: %+v, %v", r, err)
	}
	if err := e.Start(ctx, "0.12.1", *rel); !errors.Is(err, ErrRunning) {
		t.Fatalf("second start: %v", err)
	}
	// Done.
	os.WriteFile(filepath.Join(e.Dir, "update.log"), []byte("Setting up dreamhub (0.13.0) ...\ndreamhub: the launcher plugin for the TV screen is new or changed.\nexit=0\n"), 0o600)
	r, _ = e.LastRun(ctx)
	if !r.Finished || !r.OK || !r.PluginChanged {
		t.Fatalf("done: %+v", r)
	}
	os.WriteFile(filepath.Join(e.Dir, "update.log"), []byte("dpkg: error\nexit=1\n"), 0o600)
	r, _ = e.LastRun(ctx)
	if !r.Finished || r.OK || !strings.Contains(r.Output, "dpkg: error") {
		t.Fatalf("failed: %+v", r)
	}
}

func TestChecksumMismatch(t *testing.T) {
	srv := ghServer(t, "v0.13.0", "dreamhub_0.13.0_arm64.deb", []byte("tampered"), "sha256:"+strings.Repeat("a", 64))
	f := &fake{}
	e := &Exec{Dir: t.TempDir(), UnitDir: t.TempDir(), SourcesDir: t.TempDir(), Command: f.run, APIBase: srv.URL}
	ctx := context.Background()
	rel, err := e.Latest(ctx, "0.12.1")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(ctx, "0.12.1", *rel); !errors.Is(err, ErrChecksum) {
		t.Fatalf("Start = %v", err)
	}
	if f.started() != nil {
		t.Fatal("installed a download that doesn't match")
	}
	if left, _ := filepath.Glob(filepath.Join(e.Dir, "*.deb*")); len(left) > 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestGitHubServerPackageAndMissingAsset(t *testing.T) {
	srv := ghServer(t, "v0.13.0", "dreamhub_0.13.0_arm64.deb", []byte("x"), "sha256:"+strings.Repeat("b", 64))
	f := &fake{server: true}
	e := &Exec{Dir: t.TempDir(), UnitDir: t.TempDir(), SourcesDir: t.TempDir(), Command: f.run, APIBase: srv.URL}
	if _, err := e.Latest(context.Background(), "0.12.1"); !errors.Is(err, ErrNoAsset) {
		t.Fatalf("server install found the box package: %v", err)
	}
}

func TestStartFromFeed(t *testing.T) {
	f := &fake{}
	e := &Exec{Dir: t.TempDir(), UnitDir: t.TempDir(), Command: f.run}
	if err := e.Start(context.Background(), "0.12.1", Release{Version: "0.13.0", Source: SourceFeed, Package: "dreamhub"}); err != nil {
		t.Fatal(err)
	}
	script, _ := os.ReadFile(filepath.Join(e.Dir, "update.sh"))
	if !strings.Contains(string(script), "install --only-upgrade dreamhub") {
		t.Fatalf("script = %s", script)
	}
	if err := e.Start(context.Background(), "0.12.1", Release{Version: "0.13.0; rm -rf /", Source: SourceFeed, Package: "dreamhub"}); err == nil {
		t.Fatal("accepted a version a shell would read")
	}
	f.runFail = true
	if err := e.Start(context.Background(), "0.12.1", Release{Version: "0.13.0", Source: SourceFeed, Package: "dreamhub"}); err == nil {
		t.Fatal("systemctl start failing went unnoticed")
	}
}

// A plan minutes old must not install over a version that is already as new:
// dpkg -i would downgrade.
func TestStartRefusesAnInstalledVersionThatIsNotOlder(t *testing.T) {
	f := &fake{installed: "0.14.0"}
	e := &Exec{Dir: t.TempDir(), UnitDir: t.TempDir(), Command: f.run}
	err := e.Start(context.Background(), "0.12.1", Release{Version: "0.13.0", Source: SourceFeed, Package: "dreamhub"})
	if !errors.Is(err, ErrNotNewer) || f.started() != nil {
		t.Fatalf("Start = %v, started %v", err, f.started())
	}
	f.installed = "0.13.0~rc1"
	if err := e.Start(context.Background(), "0.13.0~rc1", Release{Version: "0.13.0", Source: SourceFeed, Package: "dreamhub"}); err != nil {
		t.Fatalf("the release over its candidate: %v", err)
	}
}

// An install that never started leaves nothing for the card to report on.
func TestStartThatFailsToLaunchLeavesNoRun(t *testing.T) {
	f := &fake{runFail: true}
	e := &Exec{Dir: t.TempDir(), UnitDir: t.TempDir(), Command: f.run}
	if err := e.Start(context.Background(), "0.12.1", Release{Version: "0.13.0", Source: SourceFeed, Package: "dreamhub"}); err == nil {
		t.Fatal("expected an error")
	}
	if r, err := e.LastRun(context.Background()); r != nil || err != nil {
		t.Fatalf("LastRun = %+v, %v", r, err)
	}
}

// The release on GitHub comes before the feed is published: a feed that
// shows nothing newer (yet) must not hide it, and a feed that is down must not
// stop the check.
func TestLatestFindsAReleaseTheFeedDoesNotHaveYet(t *testing.T) {
	deb := []byte("x")
	sum := sha256.Sum256(deb)
	srv := ghServer(t, "v0.13.0", "dreamhub_0.13.0_arm64.deb", deb, "sha256:"+hex.EncodeToString(sum[:]))
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "dreamhub.list"), []byte("deb [trusted=yes] https://antonbier.github.io/DreamHub-releases/apt/arm64 ./\n"), 0o644)
	f := &fake{policy: "dreamhub:\n  Installed: 0.12.1\n  Candidate: 0.12.1\n"}
	e := &Exec{SourcesDir: dir, Command: f.run, APIBase: srv.URL}
	rel, err := e.Latest(context.Background(), "0.12.1")
	if err != nil || rel == nil || rel.Source != SourceGitHub || rel.Version != "0.13.0" {
		t.Fatalf("stale feed: %+v, %v", rel, err)
	}
	// Both have it: the feed wins.
	f.policy = "dreamhub:\n  Installed: 0.12.1\n  Candidate: 0.13.0\n"
	if rel, _ := e.Latest(context.Background(), "0.12.1"); rel == nil || rel.Source != SourceFeed {
		t.Fatalf("both: %+v", rel)
	}
	// Both have nothing newer: nil, no error.
	if rel, err := e.Latest(context.Background(), "0.13.0"); rel != nil || err != nil {
		t.Fatalf("up to date: %+v, %v", rel, err)
	}
}

// The container flavor asks GitHub only: no dpkg, no apt, no package asset,
// and nothing can be installed.
func TestContainerOnlyLooksForARelease(t *testing.T) {
	srv := ghServer(t, "v0.13.0", "unrelated.txt", []byte("x"), "")
	f := &fake{}
	e := &Exec{Dir: t.TempDir(), Command: f.run, APIBase: srv.URL, Container: true}
	ctx := context.Background()
	rel, err := e.Latest(ctx, "0.12.1")
	if err != nil || rel == nil || rel.Version != "0.13.0" || rel.DebURL != "" || rel.Notes != "### Fixed\n\n- Live TV" {
		t.Fatalf("Latest = %+v, %v", rel, err)
	}
	if rel, err := e.Latest(ctx, "0.13.0"); rel != nil || err != nil {
		t.Fatalf("up to date: %+v, %v", rel, err)
	}
	if err := e.Start(ctx, "0.12.1", Release{Version: "0.13.0", Package: "dreamhub"}); !errors.Is(err, ErrContainer) {
		t.Fatalf("Start: %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("ran programs: %v", f.calls)
	}
}
