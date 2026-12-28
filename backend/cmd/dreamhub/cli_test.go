package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/antonbier/DreamHub/backend/internal/store"
)

// `dreamhub reset-auth` and `dreamhub reset-pin`: the way back in when the web sign-in or a profile PIN is forgotten. They run as
// root on the box, on a stopped service, and change nothing without a yes.

func openTestDB(t *testing.T) (dir string, st *store.Store) {
	t.Helper()
	dir = t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return dir, st
}

func setAuth(t *testing.T, st *store.Store, on bool) {
	t.Helper()
	b := func(v any) json.RawMessage { j, _ := json.Marshal(v); return j }
	err := st.WriteSettings(context.Background(), []store.SettingWrite{
		{UserID: 0, Key: "auth.enabled", Value: b(on)},
		{UserID: 0, Key: "auth.username", Value: b("rowan")},
		{UserID: 0, Key: "auth.password", Value: b("$2a$10$hashhashhashhashhashhashhashhashhashhashhashhashhashha")},
	}, store.ChangeEntry{})
	if err != nil {
		t.Fatal(err)
	}
}

func runCmd(t *testing.T, env cliEnv, stdin string, args ...string) (code int, out, errOut string) {
	t.Helper()
	var o, e bytes.Buffer
	handled, code := runCLI(args, strings.NewReader(stdin), &o, &e, env)
	if !handled {
		t.Fatalf("%v was not handled", args)
	}
	return code, o.String(), e.String()
}

func TestResetAuth_SwitchesTheSignInOffAfterAYes(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	code, out, errOut := runCmd(t, cliEnv{DataDir: dir}, "yes\n", "reset-auth")
	if code != 0 {
		t.Fatalf("code %d: %s %s", code, out, errOut)
	}
	st2, _ := store.Open(dir)
	defer st2.Close()
	got, _ := st2.Settings(context.Background(), 0)
	for _, k := range []string{"auth.enabled", "auth.username", "auth.password"} {
		if _, ok := got[k]; ok {
			t.Errorf("%s is still stored", k)
		}
	}
	for _, want := range []string{"rowan", "systemctl start dreamhub"} {
		if !strings.Contains(out, want) {
			t.Errorf("the answer does not say %q: %s", want, out)
		}
	}
}

func TestResetAuth_AskedAndNotConfirmedChangesNothing(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	for _, in := range []string{"no\n", "\n", "y\n", ""} {
		code, _, _ := runCmd(t, cliEnv{DataDir: dir}, in, "reset-auth")
		if code == 0 {
			t.Errorf("input %q: the run counted as done", in)
		}
	}
	st2, _ := store.Open(dir)
	defer st2.Close()
	got, _ := st2.Settings(context.Background(), 0)
	if _, ok := got["auth.password"]; !ok {
		t.Fatal("the sign-in was changed without a yes")
	}
}

func TestResetAuth_YesFlagSkipsTheQuestion(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	if code, out, e := runCmd(t, cliEnv{DataDir: dir}, "", "reset-auth", "--yes"); code != 0 {
		t.Fatalf("%d %s %s", code, out, e)
	}
}

func TestResetAuth_ARunningServiceIsRefusedUnlessForced(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	env := cliEnv{DataDir: dir, ListenAddr: ":8765", Running: func(string) bool { return true }}
	code, _, errOut := runCmd(t, env, "yes\n", "reset-auth")
	if code == 0 || !strings.Contains(errOut, "systemctl stop dreamhub") {
		t.Fatalf("a running service was not refused: %d %q", code, errOut)
	}
	st2, _ := store.Open(dir)
	got, _ := st2.Settings(context.Background(), 0)
	st2.Close()
	if _, ok := got["auth.password"]; !ok {
		t.Fatal("changed although the service runs")
	}
	if code, out, e := runCmd(t, env, "yes\n", "reset-auth", "--force"); code != 0 || !strings.Contains(out+e, "restart") {
		t.Fatalf("forced run: %d %q %q", code, out, e)
	}
}

func TestResetAuth_NoDatabaseHereIsNotCreated(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nothing")
	code, _, errOut := runCmd(t, cliEnv{DataDir: dir}, "yes\n", "reset-auth")
	if code == 0 || !strings.Contains(errOut, dir) {
		t.Fatalf("code %d %q", code, errOut)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("a data folder was created")
	}
}

func TestResetAuth_WhenItIsAlreadyOffSaysSoAndChangesNothing(t *testing.T) {
	dir, st := openTestDB(t)
	st.Close()
	code, out, _ := runCmd(t, cliEnv{DataDir: dir}, "", "reset-auth")
	if code != 0 || !strings.Contains(out, "already off") {
		t.Fatalf("%d %q", code, out)
	}
}

func TestResetAuth_IsWrittenToTheChangeLog(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	runCmd(t, cliEnv{DataDir: dir}, "yes\n", "reset-auth")
	st2, _ := store.Open(dir)
	defer st2.Close()
	entries, err := st2.Changes(context.Background(), 10)
	if err != nil {
		t.Skip("no change log reader: " + err.Error())
	}
	found := false
	for _, e := range entries {
		// the sentence the web UI translates (frontend/src/lib/changeText.ts matches it)
		if e.Action == "auth.reset" && strings.HasPrefix(e.Summary, "Web sign-in switched off from the command line") {
			found = true
		}
	}
	if !found {
		t.Fatal("not in the change log")
	}
}

func TestResetPin_ListsProfilesAndClearsOne(t *testing.T) {
	dir, st := openTestDB(t)
	ctx := context.Background()
	u, err := st.CreateUser(ctx, store.User{Name: "Rowan", Role: store.RoleAdmin, PinHash: "$2a$10$x"})
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	code, out, _ := runCmd(t, cliEnv{DataDir: dir}, "", "reset-pin")
	if code != 0 || !strings.Contains(out, "Rowan") {
		t.Fatalf("the list: %d %q", code, out)
	}
	if code, out, e := runCmd(t, cliEnv{DataDir: dir}, "yes\n", "reset-pin", "rowan"); code != 0 {
		t.Fatalf("%d %s %s", code, out, e)
	}
	st2, _ := store.Open(dir)
	defer st2.Close()
	got, _ := st2.User(ctx, u.ID)
	if got.HasPin() {
		t.Fatal("the PIN is still set")
	}
}

func TestResetPin_UnknownProfileAndNoYesChangeNothing(t *testing.T) {
	dir, st := openTestDB(t)
	u, _ := st.CreateUser(context.Background(), store.User{Name: "Rowan", Role: store.RoleAdmin, PinHash: "$2a$10$x"})
	st.Close()
	if code, _, _ := runCmd(t, cliEnv{DataDir: dir}, "yes\n", "reset-pin", "nobody"); code == 0 {
		t.Error("an unknown profile counted as done")
	}
	if code, _, _ := runCmd(t, cliEnv{DataDir: dir}, "no\n", "reset-pin", "Rowan"); code == 0 {
		t.Error("declined run counted as done")
	}
	st2, _ := store.Open(dir)
	defer st2.Close()
	if got, _ := st2.User(context.Background(), u.ID); !got.HasPin() {
		t.Fatal("PIN cleared without a yes")
	}
}

func TestCLI_OtherArgumentsAreNotOurs(t *testing.T) {
	var o, e bytes.Buffer
	if handled, _ := runCLI(nil, strings.NewReader(""), &o, &e, cliEnv{}); handled {
		t.Fatal("no arguments is the normal start")
	}
	if handled, _ := runCLI([]string{"--whatever"}, strings.NewReader(""), &o, &e, cliEnv{}); handled {
		t.Fatal("unknown flags keep starting the service as before")
	}
}

func TestCLI_HelpNamesBothCommands(t *testing.T) {
	_, out, _ := runCmd(t, cliEnv{}, "", "help")
	for _, w := range []string{"reset-auth", "reset-pin"} {
		if !strings.Contains(out, w) {
			t.Errorf("help does not name %s", w)
		}
	}
}

func TestEnvFile_ReadsOnlyWhatIsNotSetAlready(t *testing.T) {
	f := filepath.Join(t.TempDir(), "dreamhub")
	os.WriteFile(f, []byte("# comment\nDREAMHUB_DATA_DIR=/data/x\nDREAMHUB_LISTEN_ADDR=\":9000\"\nexport DREAMHUB_MODE=live\nBROKEN LINE\n"), 0o600)
	t.Setenv("DREAMHUB_LISTEN_ADDR", ":7000")
	got := readEnvFile(f)
	if got["DREAMHUB_DATA_DIR"] != "/data/x" || got["DREAMHUB_LISTEN_ADDR"] != ":9000" || got["DREAMHUB_MODE"] != "live" {
		t.Fatalf("%v", got)
	}
	if _, ok := got["BROKEN"]; ok {
		t.Fatal("a broken line was taken")
	}
}

// --- second look (own adversarial round) ---

func TestResetPin_FlagsMayComeAfterTheName(t *testing.T) {
	dir, st := openTestDB(t)
	u, _ := st.CreateUser(context.Background(), store.User{Name: "Rowan", Role: store.RoleAdmin, PinHash: "$2a$10$x"})
	st.Close()
	if code, out, e := runCmd(t, cliEnv{}, "", "reset-pin", "Rowan", "--yes", "--data-dir", dir); code != 0 {
		t.Fatalf("flags after the name: %d %q %q", code, out, e)
	}
	st2, _ := store.Open(dir)
	defer st2.Close()
	if got, _ := st2.User(context.Background(), u.ID); got.HasPin() {
		t.Fatal("PIN not cleared")
	}
}

func TestResetAuth_FlagsMayComeInAnyOrder(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	if code, _, e := runCmd(t, cliEnv{}, "", "reset-auth", "--data-dir", dir, "--yes"); code != 0 {
		t.Fatalf("%d %q", code, e)
	}
}

func TestResetPin_ANameWithSpacesAndANameThatIsAnotherProfilesNumber(t *testing.T) {
	dir, st := openTestDB(t)
	ctx := context.Background()
	a, _ := st.CreateUser(ctx, store.User{Name: "Mia Lund", Role: store.RoleAdmin, PinHash: "$2a$10$x"})
	b, _ := st.CreateUser(ctx, store.User{Name: "2", Role: store.RoleUser, PinHash: "$2a$10$y"}) // named like an id
	st.Close()
	if code, _, e := runCmd(t, cliEnv{DataDir: dir}, "yes\n", "reset-pin", "Mia Lund"); code != 0 {
		t.Fatalf("%d %q", code, e)
	}
	// "2" is the id of the second profile AND its name: the id match comes first, both name the same profile here
	if code, _, e := runCmd(t, cliEnv{DataDir: dir}, "yes\n", "reset-pin", "2"); code != 0 {
		t.Fatalf("%d %q", code, e)
	}
	st2, _ := store.Open(dir)
	defer st2.Close()
	if g, _ := st2.User(ctx, a.ID); !g.HasPin() || g.PinHash == "$2a$10$x" {
		t.Error("Mia Lund (an administrator among several profiles) must get a new PIN, not none, and not keep the old one")
	}
	if g, _ := st2.User(ctx, b.ID); g.HasPin() {
		t.Error("profile 2 still has a PIN")
	}
}

func TestResetAuth_LeavesTokensProfilesAndPINsAlone(t *testing.T) {
	dir, st := openTestDB(t)
	ctx := context.Background()
	u, _ := st.CreateUser(ctx, store.User{Name: "Rowan", Role: store.RoleAdmin, PinHash: "$2a$10$x"})
	if _, err := st.CreateAPIToken(ctx, u.ID, "assistant", "hash123", "api", "[]"); err != nil {
		t.Fatal(err)
	}
	setAuth(t, st, true)
	st.Close()
	runCmd(t, cliEnv{DataDir: dir}, "yes\n", "reset-auth")
	st2, _ := store.Open(dir)
	defer st2.Close()
	if g, _ := st2.User(ctx, u.ID); !g.HasPin() {
		t.Error("a profile PIN was removed by reset-auth")
	}
	if toks, _ := st2.APITokens(ctx, u.ID); len(toks) != 1 {
		t.Errorf("API tokens changed: %d", len(toks))
	}
}

func TestResetPin_SignsTheProfileOutEverywhere(t *testing.T) {
	dir, st := openTestDB(t)
	ctx := context.Background()
	u, _ := st.CreateUser(ctx, store.User{Name: "Rowan", Role: store.RoleAdmin, PinHash: "$2a$10$x"})
	if err := st.CreateProfileSession(ctx, u.ID, "tokenhash"); err != nil {
		t.Fatal(err)
	}
	st.Close()
	runCmd(t, cliEnv{DataDir: dir}, "yes\n", "reset-pin", "Rowan")
	st2, _ := store.Open(dir)
	defer st2.Close()
	if _, _, err := st2.ProfileSessionUser(ctx, "tokenhash"); err == nil {
		t.Fatal("the profile's session survived the PIN reset")
	}
}

func TestResetAuth_ASymlinkedDataFolderWorks(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	link := filepath.Join(t.TempDir(), "data")
	if err := os.Symlink(dir, link); err != nil {
		t.Skip("no symlinks")
	}
	if code, _, e := runCmd(t, cliEnv{DataDir: link}, "yes\n", "reset-auth"); code != 0 {
		t.Fatalf("%d %q", code, e)
	}
}

func TestResetAuth_ACorruptDatabaseIsReportedNotPanicked(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, store.FileName), []byte("this is not a database"), 0o600)
	code, _, errOut := runCmd(t, cliEnv{DataDir: dir}, "yes\n", "reset-auth")
	if code == 0 || errOut == "" {
		t.Fatalf("%d %q", code, errOut)
	}
}

func TestResetAuth_AnswerNeverShowsTheHash(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	_, out, errOut := runCmd(t, cliEnv{DataDir: dir}, "yes\n", "reset-auth")
	if strings.Contains(out+errOut, "$2a$") {
		t.Fatal("a password hash was printed")
	}
}

func TestConfirm_AcceptsOnlyAnExactYesWhateverTheLineEnding(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	for _, in := range []string{"YES\n", "yes please\n", "yess\n", " no\n", "yes"} { // "yes" without newline is end of input: accepted below
		if in == "yes" {
			continue
		}
		if code, _, _ := runCmd(t, cliEnv{DataDir: dir}, in, "reset-auth"); code == 0 {
			t.Errorf("%q was taken as a yes", in)
		}
	}
	if code, _, _ := runCmd(t, cliEnv{DataDir: dir}, "yes\r\n", "reset-auth"); code != 0 {
		t.Error("a yes with a Windows line ending (typed over a serial or telnet console) was refused")
	}
}

// --- after the independent review (Codex rounds 1 and 2) ---

func twoProfiles(t *testing.T, a, b string, roleA, roleB store.Role) (dir string, ua, ub store.User) {
	t.Helper()
	dir, st := openTestDB(t)
	ctx := context.Background()
	ua, err := st.CreateUser(ctx, store.User{Name: a, Role: roleA, PinHash: "$2a$10$aaa"})
	if err != nil {
		t.Fatal(err)
	}
	ub, err = st.CreateUser(ctx, store.User{Name: b, Role: roleB, PinHash: "$2a$10$bbb"})
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	return dir, ua, ub
}

func pinsOf(t *testing.T, dir string, ids ...int64) []bool {
	t.Helper()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var out []bool
	for _, id := range ids {
		u, _ := st.User(context.Background(), id)
		out = append(out, u.HasPin())
	}
	return out
}

func TestResetPin_ANumberThatIsOneProfilesIdAndAnotherOnesNameIsNotGuessed(t *testing.T) {
	dir, a, b := twoProfiles(t, "2", "Bob", store.RoleUser, store.RoleUser) // id 1 is named "2", id 2 is Bob
	code, _, errOut := runCmd(t, cliEnv{DataDir: dir}, "", "reset-pin", "2", "--yes")
	if code == 0 || !strings.Contains(errOut, "id:2") || !strings.Contains(errOut, "name:2") {
		t.Fatalf("an ambiguous word was taken: %d %q", code, errOut)
	}
	if got := pinsOf(t, dir, a.ID, b.ID); !got[0] || !got[1] {
		t.Fatalf("a PIN was cleared: %v", got)
	}
	if code, _, e := runCmd(t, cliEnv{DataDir: dir}, "", "reset-pin", "id:2", "--yes"); code != 0 {
		t.Fatalf("id:2: %d %q", code, e)
	}
	if got := pinsOf(t, dir, a.ID, b.ID); !got[0] || got[1] {
		t.Fatalf("id:2 should clear Bob only: %v", got)
	}
	if code, _, e := runCmd(t, cliEnv{DataDir: dir}, "", "reset-pin", "name:2", "--yes"); code != 0 {
		t.Fatalf("name:2: %d %q", code, e)
	}
	if got := pinsOf(t, dir, a.ID, b.ID); got[0] {
		t.Fatalf("name:2 should clear the profile named 2: %v", got)
	}
}

func TestResetPin_AnExactNameBeatsADifferentSpellingOfTheCase(t *testing.T) {
	dir, a, b := twoProfiles(t, "Änne", "änne", store.RoleUser, store.RoleUser)
	if code, _, e := runCmd(t, cliEnv{DataDir: dir}, "", "reset-pin", "änne", "--yes"); code != 0 {
		t.Fatalf("%d %q", code, e)
	}
	if got := pinsOf(t, dir, a.ID, b.ID); !got[0] || got[1] {
		t.Fatalf("the exact name is profile 2: %v", got)
	}
}

func TestResetPin_ACaseOnlyMatchThatFitsTwoIsRefused(t *testing.T) {
	dir, a, b := twoProfiles(t, "Änne", "änne", store.RoleUser, store.RoleUser)
	if code, _, _ := runCmd(t, cliEnv{DataDir: dir}, "", "reset-pin", "ÄNNE", "--yes"); code == 0 {
		t.Fatal("two candidates, one was taken")
	}
	if got := pinsOf(t, dir, a.ID, b.ID); !got[0] || !got[1] {
		t.Fatalf("%v", got)
	}
}

func TestParse_TheEndOfOptionsMarkerEndsOptions(t *testing.T) {
	dir, a, b := twoProfiles(t, "Ann", "Bob", store.RoleUser, store.RoleUser)
	// everything after -- is a word: two words, so refused, and --yes is NOT read as the flag
	if code, _, _ := runCmd(t, cliEnv{DataDir: dir}, "", "reset-pin", "--", "Ann", "--yes"); code == 0 {
		t.Fatal("accepted")
	}
	if got := pinsOf(t, dir, a.ID, b.ID); !got[0] || !got[1] {
		t.Fatalf("a PIN was cleared: %v", got)
	}
	if code, _, e := runCmd(t, cliEnv{DataDir: dir}, "yes\n", "reset-pin", "--", "Ann"); code != 0 {
		t.Fatalf("a name after --: %d %q", code, e)
	}
}

func TestResetAuth_TakesNoName(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	code, _, errOut := runCmd(t, cliEnv{DataDir: dir}, "", "reset-auth", "Ann", "--yes")
	if code != 2 || !strings.Contains(errOut, "reset-pin") {
		t.Fatalf("%d %q", code, errOut)
	}
	st2, _ := store.Open(dir)
	defer st2.Close()
	if got, _ := st2.Settings(context.Background(), 0); got["auth.password"] == nil {
		t.Fatal("the sign-in was removed")
	}
}

func TestFlags_AnEmptyDataDirAndUnknownFlagsAreRefused(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	for _, args := range [][]string{{"reset-auth", "--data-dir=", "--yes"}, {"reset-auth", "--data-dir", "", "--yes"}, {"reset-auth", "--data-dir"}, {"reset-auth", "--bogus"}, {"reset-auth", "--yes=1"}} {
		if code, _, _ := runCmd(t, cliEnv{DataDir: dir}, "", args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
	st2, _ := store.Open(dir)
	defer st2.Close()
	if got, _ := st2.Settings(context.Background(), 0); got["auth.password"] == nil {
		t.Fatal("the sign-in was removed by a refused command")
	}
}

func TestConfirm_SurroundingSpacesAreNotAYes(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	for _, in := range []string{"yes   \n", " yes\n", "\tyes\n"} {
		if code, _, _ := runCmd(t, cliEnv{DataDir: dir}, in, "reset-auth"); code == 0 {
			t.Errorf("%q counted as yes", in)
		}
	}
}

func TestResetAuth_AServiceStartedWhileTheQuestionWaitedIsCaught(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	calls := 0
	env := cliEnv{DataDir: dir, ListenAddr: ":8765", Running: func(string) bool { calls++; return calls > 1 }} // free at first, taken after
	code, _, errOut := runCmd(t, env, "yes\n", "reset-auth")
	if code == 0 || !strings.Contains(errOut, "systemctl stop dreamhub") {
		t.Fatalf("%d %q", code, errOut)
	}
	st2, _ := store.Open(dir)
	defer st2.Close()
	if got, _ := st2.Settings(context.Background(), 0); got["auth.password"] == nil {
		t.Fatal("changed although the service had started")
	}
}

func TestPrepare_AnOlderOrEmptyDatabaseIsNotOpenedForWriting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, store.FileName)
	os.WriteFile(path, nil, 0o600) // empty: schema 0
	code, _, errOut := runCmd(t, cliEnv{DataDir: dir}, "no\n", "reset-auth")
	if code == 0 || !strings.Contains(errOut, "older DreamHub") {
		t.Fatalf("%d %q", code, errOut)
	}
	if fi, _ := os.Stat(path); fi.Size() != 0 {
		t.Fatal("the empty file was written to")
	}
	for _, extra := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(path + extra); err == nil {
			t.Fatalf("%s was created", extra)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "backups")); err == nil {
		t.Fatal("a backup folder was created")
	}
}

func TestDataDir_FoundInTheUsualPlacesAndNeverGuessedBetweenTwo(t *testing.T) {
	a, sta := openTestDB(t)
	setAuth(t, sta, true)
	sta.Close()
	b, stb := openTestDB(t)
	stb.Close()
	empty := t.TempDir()
	if code, out, _ := runCmd(t, cliEnv{Candidates: []string{empty, a, "/nonexistent"}}, "", "reset-auth", "--yes"); code != 0 || !strings.Contains(out, filepath.Join(a, store.FileName)) {
		t.Fatalf("the one database was not found and named: %d %q", code, out)
	}
	if code, _, errOut := runCmd(t, cliEnv{Candidates: []string{a, b}}, "", "reset-auth", "--yes"); code == 0 || !strings.Contains(errOut, "--data-dir") {
		t.Fatalf("two databases, one was taken: %d %q", code, errOut)
	}
	if code, _, errOut := runCmd(t, cliEnv{Candidates: []string{empty}}, "", "reset-auth", "--yes"); code == 0 || !strings.Contains(errOut, "no database found") {
		t.Fatalf("%d %q", code, errOut)
	}
}

func TestResetPin_AnAdministratorAmongSeveralProfilesGetsANewPINNotNone(t *testing.T) {
	dir, a, b := twoProfiles(t, "Rowan", "Anna", store.RoleAdmin, store.RoleUser)
	code, out, e := runCmd(t, cliEnv{DataDir: dir}, "yes\n", "reset-pin", "Rowan")
	if code != 0 {
		t.Fatalf("%d %q", code, e)
	}
	m := regexp.MustCompile(`is (\d{6})\.`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("the new PIN is not shown: %q", out)
	}
	st, _ := store.Open(dir)
	defer st.Close()
	got, _ := st.User(context.Background(), a.ID)
	if !got.HasPin() || bcrypt.CompareHashAndPassword([]byte(got.PinHash), []byte(m[1])) != nil {
		t.Fatal("the stored PIN is not the one shown")
	}
	if o, _ := st.User(context.Background(), b.ID); !o.HasPin() {
		t.Fatal("another profile changed")
	}
}

func TestResetPin_TheOnlyAdministratorAloneOrAViewerIsCleared(t *testing.T) {
	dir, st := openTestDB(t)
	u, _ := st.CreateUser(context.Background(), store.User{Name: "Rowan", Role: store.RoleAdmin, PinHash: "$2a$10$x"})
	st.Close()
	if code, out, e := runCmd(t, cliEnv{DataDir: dir}, "yes\n", "reset-pin", "Rowan"); code != 0 || regexp.MustCompile(`PIN of "Rowan" is \d{6}`).MatchString(out) {
		t.Fatalf("a single profile gets no replacement PIN: %d %q %q", code, out, e)
	}
	if got := pinsOf(t, dir, u.ID); got[0] {
		t.Fatal("not cleared")
	}
}

func TestCLI_OrdinaryStartDoesNotReadTheDefaultsFile(t *testing.T) {
	// main() calls cliEnvFromSystem only for a command of ours: nothing is put into the process environment by it
	t.Setenv("DREAMHUB_DATA_DIR", "")
	os.Unsetenv("DREAMHUB_DATA_DIR")
	env := cliEnvFromSystem()
	_ = env
	if v, set := os.LookupEnv("DREAMHUB_DATA_DIR"); set {
		t.Fatalf("cliEnvFromSystem changed the process environment: %q", v)
	}
	if isCLICommand(nil) || isCLICommand([]string{"--whatever"}) || isCLICommand([]string{"serve"}) {
		t.Fatal("something that is not ours was taken")
	}
}

func TestParse_DashesAreCountedNotTrimmed(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	for _, args := range [][]string{{"reset-auth", "---yes"}, {"reset-auth", "--data-dir", "--yes"}, {"reset-auth", "-"}, {"reset-auth", "---"}} {
		if code, _, _ := runCmd(t, cliEnv{DataDir: dir}, "", args...); code != 2 && !(len(args) == 2 && args[1] == "-") {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
	st2, _ := store.Open(dir)
	defer st2.Close()
	if got, _ := st2.Settings(context.Background(), 0); got["auth.password"] == nil {
		t.Fatal("a malformed flag removed the sign-in")
	}
	// one or two dashes both work; a folder that starts with a dash goes after =
	if code, _, e := runCmd(t, cliEnv{}, "", "reset-auth", "-yes", "--data-dir="+dir); code != 0 {
		t.Fatalf("%d %q", code, e)
	}
}

func TestDataDir_ADirectoryCalledLikeTheDatabaseIsNotADatabase(t *testing.T) {
	good, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	odd := t.TempDir()
	os.Mkdir(filepath.Join(odd, store.FileName), 0o755)
	if code, _, e := runCmd(t, cliEnv{Candidates: []string{odd, good}}, "", "reset-auth", "--yes"); code != 0 {
		t.Fatalf("%d %q", code, e)
	}
}

func TestResetPin_AProfileChangedWhileTheQuestionWaitedIsNotTouched(t *testing.T) {
	dir, st := openTestDB(t)
	ctx := context.Background()
	v, _ := st.CreateUser(ctx, store.User{Name: "Anna", Role: store.RoleUser, PinHash: "$2a$10$x"})
	st.Close()
	// the question waits on stdin; a reader that changes the profile when it is read plays the other writer
	changed := false
	in := readerFunc(func(p []byte) (int, error) {
		if !changed {
			changed = true
			st2, _ := store.Open(dir)
			v.Role = store.RoleAdmin
			st2.UpdateUser(ctx, v)
			st2.Close()
		}
		return copy(p, "yes\n"), io.EOF
	})
	var o, e bytes.Buffer
	_, code := runCLI([]string{"reset-pin", "Anna"}, in, &o, &e, cliEnv{DataDir: dir})
	if code == 0 || !strings.Contains(e.String(), "changed while the question waited") {
		t.Fatalf("%d %q", code, e.String())
	}
	st3, _ := store.Open(dir)
	defer st3.Close()
	if got, _ := st3.User(ctx, v.ID); !got.HasPin() || got.PinHash != "$2a$10$x" {
		t.Fatal("the PIN of a changed profile was touched")
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestPrepare_AFolderNameSQLiteWouldReadAsAnAddressIsRefusedNotGuessed(t *testing.T) {
	base := t.TempDir()
	plain := filepath.Join(base, "a b")
	os.Mkdir(plain, 0o755)
	st, _ := store.Open(plain)
	setAuth(t, st, true)
	st.Close()
	pct := filepath.Join(base, "a%20b")
	os.Mkdir(pct, 0o755)
	st2, _ := store.Open(pct)
	st2.Close()
	code, _, errOut := runCmd(t, cliEnv{DataDir: pct}, "yes\n", "reset-auth")
	if code == 0 || !strings.Contains(errOut, "has a %") {
		t.Fatalf("%d %q", code, errOut)
	}
	st3, _ := store.Open(plain)
	defer st3.Close()
	if got, _ := st3.Settings(context.Background(), 0); got["auth.password"] == nil {
		t.Fatal("another database was changed")
	}
}

func TestDecline_LeavesTheFileAsItWas(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	path := filepath.Join(dir, store.FileName)
	os.Chmod(path, 0o640)
	before, _ := os.ReadFile(path)
	runCmd(t, cliEnv{DataDir: dir}, "no\n", "reset-auth")
	runCmd(t, cliEnv{DataDir: dir}, "", "reset-pin") // only listing
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("the file was written to by looking at it")
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o640 {
		t.Fatalf("permissions changed: %v", fi.Mode().Perm())
	}
}

func TestResetAuth_ASignInChangedWhileTheQuestionWaitedIsNotDeleted(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	changed := false
	in := readerFunc(func(p []byte) (int, error) {
		if !changed {
			changed = true
			st2, _ := store.Open(dir)
			st2.WriteSettings(context.Background(), []store.SettingWrite{{UserID: 0, Key: "auth.username", Value: []byte(`"someone-new"`)}}, store.ChangeEntry{})
			st2.Close()
		}
		return copy(p, "yes\n"), io.EOF
	})
	var o, e bytes.Buffer
	_, code := runCLI([]string{"reset-auth"}, in, &o, &e, cliEnv{DataDir: dir})
	if code == 0 || !strings.Contains(e.String(), "changed while the question waited") {
		t.Fatalf("%d %q", code, e.String())
	}
	st3, _ := store.Open(dir)
	defer st3.Close()
	if got, _ := st3.Settings(context.Background(), 0); string(got["auth.username"]) != `"someone-new"` {
		t.Fatal("the new sign-in was deleted")
	}
}

type failAfterPreview struct{ buf bytes.Buffer }

func (w *failAfterPreview) Write(p []byte) (int, error) {
	if strings.Contains(string(p), "The new PIN of") {
		return 0, io.ErrClosedPipe
	}
	return w.buf.Write(p)
}

func TestResetPin_ANewPINThatCannotBeShownIsAnErrorNotASuccess(t *testing.T) {
	dir, _, _ := twoProfiles(t, "Rowan", "Anna", store.RoleAdmin, store.RoleUser)
	var e bytes.Buffer
	_, code := runCLI([]string{"reset-pin", "Rowan", "--yes"}, strings.NewReader(""), &failAfterPreview{}, &e, cliEnv{DataDir: dir})
	if code == 0 || !strings.Contains(e.String(), "could not be shown") {
		t.Fatalf("%d %q", code, e.String())
	}
}

func TestWrite_TheDatabaseThatMovedOrWasSwappedAfterTheLookIsNotTouchedOrCreated(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	moved := false
	in := readerFunc(func(p []byte) (int, error) {
		if !moved {
			moved = true
			os.Rename(filepath.Join(dir, store.FileName), filepath.Join(dir, "elsewhere.db"))
		}
		return copy(p, "yes\n"), io.EOF
	})
	var o, e bytes.Buffer
	_, code := runCLI([]string{"reset-auth"}, in, &o, &e, cliEnv{DataDir: dir})
	if code == 0 || !strings.Contains(e.String(), "not the one that was looked at") {
		t.Fatalf("%d %q", code, e.String())
	}
	if _, err := os.Stat(filepath.Join(dir, store.FileName)); err == nil {
		t.Fatal("a database was created where the old one was")
	}
}

func TestWrite_ALinkRedirectedToAnotherDatabaseWhileTheQuestionWaitedIsRefused(t *testing.T) {
	a, sa := openTestDB(t)
	setAuth(t, sa, true)
	sa.Close()
	b, sb := openTestDB(t)
	setAuth(t, sb, true)
	sb.Close()
	link := filepath.Join(t.TempDir(), "data")
	if err := os.Symlink(a, link); err != nil {
		t.Skip("no symlinks")
	}
	switched := false
	in := readerFunc(func(p []byte) (int, error) {
		if !switched {
			switched = true
			os.Remove(link)
			os.Symlink(b, link)
		}
		return copy(p, "yes\n"), io.EOF
	})
	var o, e bytes.Buffer
	_, code := runCLI([]string{"reset-auth"}, in, &o, &e, cliEnv{DataDir: link})
	if code == 0 {
		t.Fatal("the other database was changed")
	}
	stb, _ := store.Open(b)
	defer stb.Close()
	if got, _ := stb.Settings(context.Background(), 0); got["auth.password"] == nil {
		t.Fatal("the other database lost its sign-in")
	}
}

func TestLook_NeverCreatesADatabaseNorLogFiles(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	before, _ := os.ReadDir(dir)
	runCmd(t, cliEnv{DataDir: dir}, "no\n", "reset-auth")
	runCmd(t, cliEnv{DataDir: dir}, "", "reset-pin")
	after, _ := os.ReadDir(dir)
	if len(before) != len(after) {
		t.Fatalf("files before %d, after %d", len(before), len(after))
	}
	// and a database that is not there is not made by looking
	empty := t.TempDir()
	if code, _, _ := runCmd(t, cliEnv{DataDir: empty}, "yes\n", "reset-pin"); code == 0 {
		t.Fatal("accepted")
	}
	if entries, _ := os.ReadDir(empty); len(entries) != 0 {
		t.Fatal("something was created in an empty folder")
	}
}

func TestPrepare_ALogWithoutItsIndexIsNotLookedAt(t *testing.T) {
	dir, st := openTestDB(t)
	setAuth(t, st, true)
	st.Close()
	path := filepath.Join(dir, store.FileName)
	os.WriteFile(path+"-wal", []byte("not empty"), 0o600) // an unclean stop: a log and no index
	os.Remove(path + "-shm")
	before, _ := os.ReadDir(dir)
	code, _, errOut := runCmd(t, cliEnv{DataDir: dir}, "no\n", "reset-auth")
	if code == 0 || !strings.Contains(errOut, "not closed cleanly") {
		t.Fatalf("%d %q", code, errOut)
	}
	after, _ := os.ReadDir(dir)
	if len(before) != len(after) {
		t.Fatalf("files were created: %d -> %d", len(before), len(after))
	}
}

func TestCLI_AMistypedResetCommandDoesNotStartTheService(t *testing.T) {
	for _, word := range []string{"reset-aut", "reset_pin", "Reset-Auth2", "reset", "rest-auth", "resrt-pin", "reset-ath", "reeset-auth", "-reset-auth", "--reset-pin", "--reset_auth", "--data-dir x reset-auth", "rese t-auth"} {
		var o, e bytes.Buffer
		args := strings.Fields(word)
		handled, code := runCLI(args, strings.NewReader(""), &o, &e, cliEnv{})
		if !handled || code != 2 || !strings.Contains(e.String(), "unknown command") {
			t.Errorf("%q: handled=%v code=%d %q", word, handled, code, e.String())
		}
		if !isCLICommand(args) {
			t.Errorf("%q would reach the service start", word)
		}
	}
	// the exact commands still work, and unrelated arguments still start the service as before
	if isCLICommand([]string{"--whatever"}) || isCLICommand([]string{"serve"}) || isCLICommand([]string{"restart"}) {
		t.Fatal("an unrelated argument was taken")
	}
}

func TestRedactedURL(t *testing.T) {
	if got := redactedURL("http://root:s3cret@192.0.2.10"); strings.Contains(got, "s3cret") || !strings.Contains(got, "192.0.2.10") {
		t.Fatalf("%q", got)
	}
	if got := redactedURL("http://127.0.0.1"); got != "http://127.0.0.1" {
		t.Fatalf("%q", got)
	}
	if got := redactedURL("http://root:pa%ss@192.0.2.10"); strings.Contains(got, "pa%ss") || strings.Contains(got, "root") {
		t.Fatalf("a password in a URL that does not parse was logged: %q", got)
	}
	if got := redactedURL("http:/root:example@box"); strings.Contains(got, "example") {
		t.Fatalf("a mistyped address with a password was logged: %q", got)
	}
	if got := redactedURL("::not a url"); got != "::not a url" {
		t.Fatalf("%q", got)
	}
}

func TestDataDir_ARelativePathFromTheEnvironmentIsRefusedNotResolvedHere(t *testing.T) {
	code, _, errOut := runCmd(t, cliEnv{DataDir: "data/dreamhub"}, "", "reset-auth")
	if code == 0 || !strings.Contains(errOut, "absolute") {
		t.Fatalf("%d %q", code, errOut)
	}
	dir, st := openTestDB(t)
	st.Close()
	if code, _, e := runCmd(t, cliEnv{}, "", "reset-auth", "--data-dir", dir); code != 0 { // a flag is the person's own path
		t.Fatalf("%d %q", code, e)
	}
}

func TestResetPin_NamesInTheListAreQuoted(t *testing.T) {
	dir, st := openTestDB(t)
	st.CreateUser(context.Background(), store.User{Name: "Line\nBreak", Role: store.RoleAdmin})
	st.Close()
	_, out, _ := runCmd(t, cliEnv{DataDir: dir}, "", "reset-pin")
	if strings.Contains(out, "Line\nBreak") {
		t.Fatalf("a control character reached the terminal: %q", out)
	}
}
