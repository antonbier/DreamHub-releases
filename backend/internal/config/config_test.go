package config

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad_ContainerVariables(t *testing.T) {
	t.Setenv("DREAMHUB_ALLOWED_HOSTS", "dreamhub.example.org, tv.example.org")
	t.Setenv("DREAMHUB_WEBCONTROL_URL", "")
	c := Load()
	if len(c.AllowedHosts) != 2 || c.AllowedHosts[1] != "tv.example.org" {
		t.Errorf("AllowedHosts: %v", c.AllowedHosts)
	}
	if c.WebControlURLSet {
		t.Error("an empty address counts as not set")
	}
	t.Setenv("DREAMHUB_WEBCONTROL_URL", "http://192.168.1.55")
	if !Load().WebControlURLSet {
		t.Error("a set address is reported")
	}
}

// The server package promises "reading only until you switch changes on",
// while the program itself defaults to on: the unit has to say off, and before
// the EnvironmentFile that `dreamhub-setup --writes` writes the switch into.
func TestServerUnit_StartsReadOnlyBeforeTheEnvironmentFile(t *testing.T) {
	raw, err := os.ReadFile("../../../packaging/server/dreamhub.service")
	if err != nil {
		t.Fatal(err)
	}
	unit := string(raw)
	off := strings.Index(unit, "\nEnvironment=DREAMHUB_ENABLE_DEVICE_WRITES=0")
	file := strings.Index(unit, "\nEnvironmentFile=")
	if off < 0 {
		t.Fatal("the server unit does not switch device writes off by default")
	}
	if file < 0 || off > file {
		t.Fatal("the writes switch must come before EnvironmentFile, or --writes cannot override it")
	}
}

// dreamhub-setup writes the box's address, which may carry a login
// (http://user:password@host): characters sed treats specially must come out
// as typed, and the file must not be readable by everyone.
func TestDreamhubSetup_KeepsALoginWithSpecialCharactersAndIsPrivate(t *testing.T) {
	box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<e2abouts><e2about><e2model>one</e2model></e2about></e2abouts>`))
	}))
	defer box.Close()
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl not available")
	}
	conf := filepath.Join(t.TempDir(), "dreamhub")
	if err := os.WriteFile(conf, []byte("#DREAMHUB_WEBCONTROL_URL=http://192.168.1.50\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	addr := "http://u:p&a|b\\c@" + strings.TrimPrefix(box.URL, "http://")
	cmd := exec.Command("sh", "../../../packaging/server/dreamhub-setup", addr)
	cmd.Env = append(os.Environ(), "DREAMHUB_DEFAULT_FILE="+conf)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("dreamhub-setup: %v\n%s", err, out)
	}
	got, _ := os.ReadFile(conf)
	if !strings.Contains(string(got), "\nDREAMHUB_WEBCONTROL_URL="+addr+"\n") && !strings.HasPrefix(string(got), "DREAMHUB_WEBCONTROL_URL="+addr+"\n") {
		t.Errorf("the address was not written as typed:\n%s", got)
	}
	if fi, _ := os.Stat(conf); fi.Mode().Perm()&0o077 != 0 {
		t.Errorf("settings file is readable by others: %v", fi.Mode().Perm())
	}
}

// "It looks at the box first and writes nothing if the address does not answer
// like a Dreambox" (manual): any web server answers something, so a NAS page
// or a 404 must be refused too, and a box that wants a login says so.
func TestDreamhubSetup_RefusesAnAddressThatIsNoDreambox(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl not available")
	}
	for name, tc := range map[string]struct {
		h    http.HandlerFunc
		want string
	}{
		"404":      {func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }, "does not answer like a Dreambox"},
		"web page": {func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>NAS login</html>")) }, "does not answer like a Dreambox"},
		"login":    {func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }, "asks for a login"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(tc.h)
			defer srv.Close()
			conf := filepath.Join(t.TempDir(), "dreamhub")
			const before = "#DREAMHUB_WEBCONTROL_URL=http://192.168.1.50\n"
			if err := os.WriteFile(conf, []byte(before), 0o644); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("sh", "../../../packaging/server/dreamhub-setup", srv.URL)
			cmd.Env = append(os.Environ(), "DREAMHUB_DEFAULT_FILE="+conf)
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("accepted:\n%s", out)
			}
			if !strings.Contains(string(out), tc.want) {
				t.Errorf("output %q, want %q", out, tc.want)
			}
			if got, _ := os.ReadFile(conf); string(got) != before {
				t.Errorf("the settings file was changed:\n%s", got)
			}
		})
	}
}

func TestLoad_TVWizardSwitch(t *testing.T) {
	t.Setenv("DREAMHUB_TV_WIZARD", "")
	if !Load().TVWizard {
		t.Error("the TV wizard and pairing are on by default")
	}
	t.Setenv("DREAMHUB_TV_WIZARD", "0")
	if Load().TVWizard {
		t.Error("DREAMHUB_TV_WIZARD=0 switches them off")
	}
	t.Setenv("DREAMHUB_TV_WIZARD", "1")
	if !Load().TVWizard {
		t.Error("DREAMHUB_TV_WIZARD=1 keeps them on")
	}
}
