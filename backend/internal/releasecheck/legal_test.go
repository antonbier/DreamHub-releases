package releasecheck

import (
	"encoding/json"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// The license of DreamHub and of what the packages contain must travel with every binary
// (docs/RELEASE.md, "Licence and documents"). These tests read the release tooling, never the network.

func TestExportDocumentListsAreConsistent(t *testing.T) {
	need(t, "python3", "git")
	read(t, scripts+"test_export_source.py") // skips in the exported tree
	for _, f := range []string{"test_export_source.py", "test_spdx_headers.py"} {
		if out, err := exec.Command("python3", "-I", scripts+f).CombinedOutput(); err != nil {
			t.Fatalf("scripts/%s failed:\n%s", f, out)
		}
	}
}

// public/THIRD_PARTY.md names exactly the Go modules both programs link (go.mod also lists modules of tools and of
// other platforms that are never linked, so go.mod itself is the wrong yardstick).
func TestThirdPartyNamesTheLinkedGoModules(t *testing.T) {
	need(t, "go")
	third := read(t, "../../../public/THIRD_PARTY.md")
	cmd := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{.Path}} {{.Version}}{{end}}", "./cmd/dreamhub", "./cmd/dreamhub-dockerd-helper")
	cmd.Dir = "../.."
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOTOOLCHAIN=local")
	out, err := cmd.Output()
	if err != nil {
		t.Skip("go list does not work here (module cache?): " + err.Error())
	}
	seen := map[string]bool{}
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Fields(l)
		if len(f) != 2 || strings.HasPrefix(f[0], "github.com/antonbier/") || seen[l] {
			continue
		}
		seen[l] = true
		if !strings.Contains(third, "| "+f[0]+" | "+f[1]+" |") {
			t.Errorf("public/THIRD_PARTY.md has no row %q (version %s): the program links it", f[0], f[1])
		}
	}
	rows := regexp.MustCompile(`(?m)^\| ((?:github\.com|golang\.org|go\.yaml\.in|modernc\.org)/[^ ]+) \| (v[^ ]+) \|`).FindAllStringSubmatch(third, -1)
	for _, r := range rows {
		if !seen[r[1]+" "+r[2]] {
			t.Errorf("public/THIRD_PARTY.md lists %s %s, which the programs do not link", r[1], r[2])
		}
	}
}

// public/THIRD_PARTY_LICENSES.txt (scripts/gen-third-party-licenses.py) holds a block for every linked module and
// every non-dev package of the lock file, at the locked version.
func TestLicenseTextsCoverTheLockFileAndTheModules(t *testing.T) {
	texts := read(t, "../../../public/THIRD_PARTY_LICENSES.txt")
	lock := read(t, "../../../frontend/package-lock.json")
	var l struct {
		Packages map[string]struct {
			Version string `json:"version"`
			Dev     bool   `json:"dev"`
		} `json:"packages"`
	}
	if err := json.Unmarshal([]byte(lock), &l); err != nil {
		t.Fatal(err)
	}
	for path, p := range l.Packages {
		if path == "" || p.Dev {
			continue
		}
		name := path[strings.LastIndex(path, "node_modules/")+len("node_modules/"):]
		if !strings.Contains(texts, "---- "+name+" "+p.Version+" ----") {
			t.Errorf("THIRD_PARTY_LICENSES.txt has no block for %s %s: run scripts/gen-third-party-licenses.py", name, p.Version)
		}
	}
	third := read(t, "../../../public/THIRD_PARTY.md")
	for _, r := range regexp.MustCompile(`(?m)^\| ((?:github\.com|golang\.org|go\.yaml\.in|modernc\.org)/[^ ]+) \| (v[^ ]+) \|`).FindAllStringSubmatch(third, -1) {
		if !strings.Contains(texts, "---- "+r[1]+" "+r[2]+" ----") {
			t.Errorf("THIRD_PARTY_LICENSES.txt has no block for %s %s", r[1], r[2])
		}
	}
	if !strings.Contains(texts, "Permission is hereby granted") && !strings.Contains(texts, "Redistribution and use") {
		t.Error("THIRD_PARTY_LICENSES.txt holds no license text at all")
	}
}

// Every package build puts the license files into /usr/share/doc/<package>/, and the image too.
func TestPackageBuildsInstallTheLicense(t *testing.T) {
	deb := read(t, scripts+"../packaging/build-deb.sh")
	for _, want := range []string{`install_legal "$SPKG" dreamhub-server`, `install_legal "$PKG" dreamhub`, "NOTICE", "THIRD_PARTY_LICENSES.txt", "/usr/share/doc/$2"} {
		if !strings.Contains(deb, want) {
			t.Errorf("packaging/build-deb.sh lacks %q", want)
		}
	}
	for _, f := range []string{"packaging/build-image.sh", "extensions/ewelink/packaging/build-deb.sh"} {
		if s := read(t, scripts+"../"+f); !strings.Contains(s, "NOTICE") || !strings.Contains(s, "LICENSE") {
			t.Errorf("%s does not install LICENSE and NOTICE", f)
		}
	}
	if s := read(t, scripts+"../packaging/docker/Dockerfile"); !strings.Contains(s, "/usr/share/doc/dreamhub/") {
		t.Error("the Dockerfile does not put the license into /usr/share/doc/dreamhub/")
	}
	if s := read(t, scripts+"../packaging/docker/.dockerignore"); !strings.Contains(s, "!legal") {
		t.Error(".dockerignore keeps the license folder out of the build context")
	}
	if s := read(t, scripts+"build-release.sh"); !strings.Contains(s, "check-package-legal.sh") {
		t.Error("build-release.sh does not check the license files of the built packages")
	}
}

func TestNoticeDoesNotPromiseWhatTheTreeLacks(t *testing.T) {
	notice := read(t, "../../../NOTICE")
	if strings.Contains(notice, "section 7(b)\n-----") {
		t.Error("NOTICE heading names only 7(b) while it also asks for marking (7(c))")
	}
	if !strings.Contains(notice, "copyright notice\nof the work as a whole") {
		t.Error("NOTICE no longer says that it is the copyright notice of the whole work (files carry none of their own)")
	}
}
