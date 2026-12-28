package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/crypto/bcrypt"

	"github.com/antonbier/DreamHub/backend/internal/store"
)

// The two ways back in when a sign-in or a PIN is forgotten:
//
//	dreamhub reset-auth     switch the web sign-in off (user name and password are removed)
//	dreamhub reset-pin      list the profiles, or clear one profile's PIN
//
// They are run on the machine itself, with the service stopped, by root or whoever owns the database: that person can read the
// database anyway, so this opens nothing the network could use. Nothing is changed without a typed yes (or --yes), a run is
// written to the change log, and nothing is written, migrated or created before the yes. Any other argument is not ours: the
// service starts as it always did.

const envFile = "/etc/default/dreamhub"

// the places a database can be when nothing says where: the box, a server package, the container image, a development run
var dataDirCandidates = []string{"/data/dreamhub", "/var/lib/dreamhub", "/config", "./.dreamhub-data"}

// cliEnv is what a run needs from its surroundings; tests set it, main fills it from the environment and the defaults file.
type cliEnv struct {
	DataDir    string // where the database is, when known (the environment, the defaults file); "": look in the usual places
	ListenAddr string
	// Running says whether something already listens on addr (the service). nil: tried by listening.
	Running func(addr string) bool
	// Candidates are the places to look when DataDir is empty (nil: dataDirCandidates).
	Candidates []string
}

// isCLICommand: whether main hands the arguments to runCLI (a command of ours, or a word that looks like a mistyped one).
func isCLICommand(args []string) bool {
	return isKnownCommand(args) || looksLikeResetCommand(args)
}

func isKnownCommand(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "help", "reset-auth", "reset-pin":
		return true
	}
	return false
}

// looksLikeResetCommand: a first word that starts with "reset" or is a spelling mistake or two away from one of our commands
// (rest-auth, resrt-pin): such a word must not start the service, which would open and migrate the database the person meant to repair.
func looksLikeResetCommand(args []string) bool {
	// every word counts (an option before the command, `--data-dir X reset-auth`, is a mistake too), and so do the first two
	// words written together (`rese t-auth`)
	for i, a := range args {
		if looksLikeResetWord(a) || (i+1 < len(args) && looksLikeResetWord(a+args[i+1])) {
			return true
		}
	}
	return false
}

func looksLikeResetWord(a string) bool {
	w := strings.ToLower(strings.TrimLeft(strings.ReplaceAll(a, "_", "-"), "-")) // --reset-pin is a mistake too
	if w == "" {
		return false
	}
	if strings.HasPrefix(w, "reset") {
		return true
	}
	return editDistance(w, "reset-auth") <= 2 || editDistance(w, "reset-pin") <= 2
}

func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

func runCLI(args []string, in io.Reader, out, errw io.Writer, env cliEnv) (handled bool, code int) {
	// A mistyped command (reset-aut, reset_pin) must not start the service and migrate a database the person meant to repair.
	if !isKnownCommand(args) && looksLikeResetCommand(args) {
		fmt.Fprintf(errw, "dreamhub: unknown command in %q. The command comes first, options after it: reset-auth, reset-pin, help.\n", strings.Join(args, " "))
		return true, 2
	}
	if !isKnownCommand(args) {
		return false, 0
	}
	switch args[0] {
	case "help":
		fmt.Fprint(out, cliHelp)
		return true, 0
	case "reset-auth":
		return true, cmdResetAuth(args[1:], in, out, errw, env)
	default:
		return true, cmdResetPin(args[1:], in, out, errw, env)
	}
}

const cliHelp = `dreamhub: the DreamHub service. Run without arguments it starts the service.

Forgotten sign-in or PIN (run on the machine itself, as root or the owner of the data folder, with the service stopped):

  systemctl stop dreamhub
  dreamhub reset-auth                switch the web sign-in off (asks first)
  dreamhub reset-pin                 list the profiles
  dreamhub reset-pin <name|id>       clear that profile's PIN (asks first; an administrator gets a new PIN
                                     shown on the screen when there are several profiles)
  systemctl start dreamhub

A profile whose name is also another profile's number is addressed as id:<number> or name:<name>.
Options: --yes (do not ask), --force (the service seems to run: change anyway, then restart it),
--data-dir <folder> (default: DREAMHUB_DATA_DIR from the environment or /etc/default/dreamhub, else the one usual place that
has a database: /data/dreamhub, /var/lib/dreamhub, /config). In a container: docker exec -it dreamhub dreamhub reset-auth --force
`

// readEnvFile reads KEY=VALUE lines (as systemd's EnvironmentFile does: comments, an optional "export", quotes); a line that is
// not one is skipped.
func readEnvFile(path string) map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" || strings.ContainsAny(k, " \t") {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		out[k] = v
	}
	return out
}

// cliEnvFromSystem: the data folder and the port as the service sees them (the environment first, then /etc/default/dreamhub).
// Only read, never put into the process environment, and only called once a command of ours was recognised.
func cliEnvFromSystem() cliEnv {
	file := readEnvFile(envFile)
	pick := func(key string) string {
		if v := os.Getenv(key); v != "" {
			return v
		}
		return file[key]
	}
	listen := pick("DREAMHUB_LISTEN_ADDR")
	if listen == "" {
		listen = ":8765"
	}
	return cliEnv{DataDir: pick("DREAMHUB_DATA_DIR"), ListenAddr: listen}
}

func portTaken(addr string) bool {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return true
	}
	ln.Close()
	return false
}

type cliFlags struct {
	yes, force bool
	dataDir    string
	rest       []string
}

// parseCLIFlags: --yes, --force, --data-dir <folder> (or --data-dir=<folder>) anywhere between the words; a lone "--" ends the
// flags and everything after it is a word; a flag it does not know is an error (exit 2).
func parseCLIFlags(args []string, errw io.Writer) (cliFlags, bool) {
	var f cliFlags
	bad := func(format string, a ...any) (cliFlags, bool) {
		fmt.Fprintf(errw, "dreamhub: "+format+"\n(dreamhub help lists the options)\n", a...)
		return f, false
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			f.rest = append(f.rest, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			f.rest = append(f.rest, a)
			continue
		}
		trimmed := strings.TrimPrefix(strings.TrimPrefix(a, "-"), "-") // one or two dashes, no more
		if strings.HasPrefix(trimmed, "-") || trimmed == "" {
			return bad("unknown option %s", a)
		}
		name, val, hasVal := strings.Cut(trimmed, "=")
		switch name {
		case "yes", "force":
			if hasVal {
				return bad("--%s takes no value", name)
			}
			if name == "yes" {
				f.yes = true
			} else {
				f.force = true
			}
		case "data-dir":
			if !hasVal {
				if i+1 >= len(args) {
					return bad("--data-dir needs a folder")
				}
				i++
				val = args[i]
				if strings.HasPrefix(val, "-") {
					return bad("--data-dir needs a folder, not %q (a folder that starts with a dash: --data-dir=<folder>)", val)
				}
			}
			if strings.TrimSpace(val) == "" {
				return bad("--data-dir is empty")
			}
			f.dataDir = val
		default:
			return bad("unknown option %s", a)
		}
	}
	return f, true
}

// dataDirFor: the folder of the database, and a refusal that says what to do when it cannot be told.
func dataDirFor(f cliFlags, env cliEnv) (string, error) {
	if f.dataDir != "" {
		return f.dataDir, nil
	}
	if env.DataDir != "" {
		if !filepath.IsAbs(env.DataDir) {
			// systemd runs the service from /, this command from wherever it is typed: the same words would be two folders
			return "", fmt.Errorf("DREAMHUB_DATA_DIR (%q) is not an absolute path; the service reads it from / and this command from here. Use an absolute path in the defaults file, or name the folder: --data-dir <folder>", env.DataDir)
		}
		return env.DataDir, nil
	}
	cands := env.Candidates
	if cands == nil {
		cands = dataDirCandidates
	}
	var found []string
	for _, c := range cands {
		if fi, err := os.Stat(filepath.Join(c, store.FileName)); err == nil && fi.Mode().IsRegular() {
			found = append(found, c)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return "", fmt.Errorf("no database found (looked in %s). Name the folder: --data-dir <folder>", strings.Join(cands, ", "))
	}
	return "", fmt.Errorf("more than one database found (%s). Name the one you mean: --data-dir <folder>", strings.Join(found, ", "))
}

func serviceRuns(f cliFlags, env cliEnv) bool {
	running := env.Running
	if running == nil {
		running = portTaken
	}
	return env.ListenAddr != "" && running(env.ListenAddr)
}

func refuseRunning(env cliEnv, errw io.Writer) {
	fmt.Fprintf(errw, "dreamhub: the service seems to be running (something listens on %s).\n"+
		"Stop it first: systemctl stop dreamhub, run this again, then systemctl start dreamhub.\n"+
		"(--force changes the database anyway; the running service only sees it after a restart.)\n", env.ListenAddr)
}

// prepare finds the database, refuses a running service, and looks at the schema WITHOUT opening it for writing: an older
// database would be migrated by opening it, an empty one initialised, and nothing may change before the yes.
func prepare(f cliFlags, env cliEnv, out, errw io.Writer) (dir string, seen os.FileInfo, ok bool) {
	dir, err := dataDirFor(f, env)
	if err != nil {
		fmt.Fprintf(errw, "dreamhub: %v\n", err)
		return "", nil, false
	}
	if store.UnsafeFolderName(dir) {
		fmt.Fprintf(errw, "dreamhub: the folder name %q has a %%, ? or # in it, which the database library reads as part of an address: it cannot be used safely here. "+
			"The service reads such a name in a special way (a %%20 becomes a space), so the database it really uses may be in a differently named folder: "+
			"do not rename anything until you know which one. Ask in the forum with the output of ls on the folder's parent.\n", dir)
		return "", nil, false
	}
	if serviceRuns(f, env) && !f.force {
		refuseRunning(env, errw)
		return "", nil, false
	}
	fi, err := os.Stat(filepath.Join(dir, store.FileName))
	if err != nil || fi.IsDir() {
		fmt.Fprintf(errw, "dreamhub: there is no database in %s. Wrong folder? (--data-dir <folder>)\n", dir)
		return "", nil, false
	}
	if store.UncleanStop(dir) {
		fmt.Fprintf(errw, "dreamhub: the database in %s was not closed cleanly (there is a log file and no index for it), and looking at it would create files.\n"+
			"Start the service once and stop it with systemctl stop dreamhub (it puts that right), then run this again.\n", dir)
		return "", nil, false
	}
	have, want, err := store.InspectSchema(dir)
	if err != nil {
		fmt.Fprintf(errw, "dreamhub: the database in %s cannot be read: %v\n", dir, err)
		return "", nil, false
	}
	if have < want {
		fmt.Fprintf(errw, "dreamhub: the database in %s is from an older DreamHub (schema %d, this one is %d) or empty, and opening it would change it.\n"+
			"Start the service once so that it brings the database up to date (systemctl start dreamhub), stop it again, then run this again.\n", dir, have, want)
		return "", nil, false
	}
	fmt.Fprintf(out, "Database: %s\n", filepath.Join(dir, store.FileName))
	return dir, fi, true
}

// lookStore opens the database for looking: read-only, nothing is written, migrated or created, permissions stay. There is no
// fallback to the ordinary store (that one creates a database where none is): a database that cannot be looked at stops the run.
func lookStore(dir string) (*store.Store, error) {
	st, err := store.OpenReadOnly(dir)
	if err != nil {
		return nil, fmt.Errorf("%w\n(If the service was killed rather than stopped, start it once and stop it cleanly with systemctl stop dreamhub, then run this again.)", err)
	}
	return st, nil
}

// sameDatabase: the file that is there now is the one that was looked at (not moved, not replaced, not a link that points
// elsewhere since), and it still exists: the write below must never create a database.
func sameDatabase(dir string, seen os.FileInfo) bool {
	now, err := os.Stat(filepath.Join(dir, store.FileName))
	return err == nil && os.SameFile(seen, now)
}

func confirm(f cliFlags, in io.Reader, out io.Writer) bool {
	if f.yes {
		return true
	}
	fmt.Fprint(out, "Type yes to go on: ")
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && err != io.EOF {
		return false
	}
	return strings.TrimRight(line, "\r\n") == "yes"
}

func cmdResetAuth(args []string, in io.Reader, out, errw io.Writer, env cliEnv) int {
	f, ok := parseCLIFlags(args, errw)
	if !ok {
		return 2
	}
	if len(f.rest) > 0 {
		fmt.Fprintf(errw, "dreamhub: reset-auth takes no name (%q): it is the web sign-in of the whole installation. For one profile's PIN use reset-pin.\n", f.rest[0])
		return 2
	}
	dir, seen, ok := prepare(f, env, out, errw)
	if !ok {
		return 1
	}
	look, err := lookStore(dir)
	if err != nil {
		fmt.Fprintf(errw, "dreamhub: the database cannot be opened: %v\n", err)
		return 1
	}
	ctx := context.Background()
	got, err := look.Settings(ctx, store.GlobalScope)
	look.Close()
	if err != nil {
		fmt.Fprintf(errw, "dreamhub: %v\n", err)
		return 1
	}
	var enabled bool
	var user string
	_ = json.Unmarshal(got["auth.enabled"], &enabled)
	_ = json.Unmarshal(got["auth.username"], &user)
	_, hasPass := got["auth.password"]
	if !enabled && user == "" && !hasPass {
		fmt.Fprintln(out, "The web sign-in is already off: nothing to do.")
		return 0
	}
	if enabled {
		fmt.Fprintf(out, "The web sign-in is ON (user %q). ", user)
	} else {
		fmt.Fprintf(out, "The web sign-in is off, a user name and password are still stored (user %q). ", user)
	}
	fmt.Fprint(out, "This switches it off and removes the user name and password. Profiles and their PINs stay.\n\n")
	if !confirm(f, in, out) {
		fmt.Fprintln(errw, "dreamhub: not confirmed, nothing changed.")
		return 1
	}
	if !f.force && serviceRuns(f, env) { // the service was started while the question waited
		refuseRunning(env, errw)
		return 1
	}
	if !sameDatabase(dir, seen) {
		fmt.Fprintln(errw, "dreamhub: the database file is not the one that was looked at any more (moved, replaced or removed): nothing was changed. Run the command again.")
		return 1
	}
	st, err := store.Open(dir) // for writing, only now
	if err != nil {
		fmt.Fprintf(errw, "dreamhub: the database cannot be opened: %v\n", err)
		return 1
	}
	defer st.Close()
	saw := map[string]string{}
	for _, k := range []string{"auth.enabled", "auth.username", "auth.password"} {
		saw[k] = string(got[k])
	}
	err = st.ResetAuthChecked(ctx, saw, store.ChangeEntry{Action: "auth.reset", Summary: "Web sign-in switched off from the command line (reset-auth)"})
	if errors.Is(err, store.ErrChanged) {
		fmt.Fprintln(errw, "dreamhub: the sign-in changed while the question waited (another change was made): nothing was changed. Run the command again.")
		return 1
	}
	if err != nil {
		fmt.Fprintf(errw, "dreamhub: %v\n", err)
		return 1
	}
	fmt.Fprintln(out, "Done. The web sign-in is off.")
	if f.force {
		fmt.Fprintln(out, "The service was running: restart it now (systemctl restart dreamhub), it only sees the change after that.")
	} else {
		fmt.Fprintln(out, "Start the service: systemctl start dreamhub. Then set a new sign-in in Settings, if you want one.")
	}
	return 0
}

// pickProfile: "id:3" and "name:Anna" are exact; a plain word is a number (an id) or a name. A name matches exactly first, a
// different spelling of the case only when that is the only candidate; a word that is one profile's id and another's name is
// refused, not guessed.
func pickProfile(users []store.User, word string) (*store.User, error) {
	byID := func(s string) *store.User {
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return nil
		}
		for i := range users {
			if users[i].ID == id {
				return &users[i]
			}
		}
		return nil
	}
	byName := func(s string) (*store.User, error) {
		for i := range users {
			if users[i].Name == s {
				return &users[i], nil
			}
		}
		var folded []*store.User
		for i := range users {
			if strings.EqualFold(users[i].Name, s) {
				folded = append(folded, &users[i])
			}
		}
		if len(folded) > 1 {
			return nil, fmt.Errorf("%q fits more than one profile by case; write the name exactly (name:<name>) or use id:<number>", s)
		}
		if len(folded) == 1 {
			return folded[0], nil
		}
		return nil, nil
	}
	switch {
	case strings.HasPrefix(word, "id:"):
		if u := byID(strings.TrimPrefix(word, "id:")); u != nil {
			return u, nil
		}
		return nil, fmt.Errorf("no profile with the number %s", strings.TrimPrefix(word, "id:"))
	case strings.HasPrefix(word, "name:"):
		u, err := byName(strings.TrimPrefix(word, "name:"))
		if err != nil || u != nil {
			return u, err
		}
		return nil, fmt.Errorf("no profile named %q", strings.TrimPrefix(word, "name:"))
	}
	u1 := byID(word)
	u2, err := byName(word)
	if err != nil {
		return nil, err
	}
	if u1 != nil && u2 != nil && u1.ID != u2.ID {
		return nil, fmt.Errorf("%s is the number of the profile %q and the name of the profile with number %d: say id:%s or name:%s", word, u1.Name, u2.ID, word, word)
	}
	if u1 != nil {
		return u1, nil
	}
	if u2 != nil {
		return u2, nil
	}
	return nil, fmt.Errorf("no profile %q", word)
}

func randomPIN() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func cmdResetPin(args []string, in io.Reader, out, errw io.Writer, env cliEnv) int {
	// A closed output pipe (`... | head`) must come back as a write error that is reported, not end the process after the PIN
	// was already changed.
	signal.Ignore(syscall.SIGPIPE)
	f, ok := parseCLIFlags(args, errw)
	if !ok {
		return 2
	}
	if len(f.rest) > 1 {
		fmt.Fprintln(errw, "dreamhub: one profile at a time (put a name with spaces in quotes).")
		return 2
	}
	dir, seen, ok := prepare(f, env, out, errw)
	if !ok {
		return 1
	}
	look, err := lookStore(dir)
	if err != nil {
		fmt.Fprintf(errw, "dreamhub: the database cannot be opened: %v\n", err)
		return 1
	}
	ctx := context.Background()
	users, err := look.Users(ctx)
	look.Close()
	if err != nil {
		fmt.Fprintf(errw, "dreamhub: %v\n", err)
		return 1
	}
	sort.Slice(users, func(i, j int) bool { return users[i].ID < users[j].ID })
	if len(f.rest) == 0 {
		fmt.Fprintln(out, "Profiles (reset-pin <name|id> clears one PIN):")
		for _, u := range users {
			pin := "no PIN"
			if u.HasPin() {
				pin = "has a PIN"
			}
			fmt.Fprintf(out, "  %d  %q  (%s, %s)\n", u.ID, u.Name, u.Role, pin)
		}
		return 0
	}
	target, err := pickProfile(users, f.rest[0])
	if err != nil {
		fmt.Fprintf(errw, "dreamhub: %v. Run reset-pin without a name to see the profiles.\n", err)
		return 1
	}
	if !target.HasPin() {
		fmt.Fprintf(out, "Profile %d %q has no PIN: nothing to do.\n", target.ID, target.Name)
		return 0
	}
	// With several profiles every administrator needs a PIN (anyone could pick the profile otherwise): such a profile gets a new
	// one, shown once, instead of none.
	newPIN := ""
	if target.Role == store.RoleAdmin && len(users) > 1 {
		if newPIN, err = randomPIN(); err != nil {
			fmt.Fprintf(errw, "dreamhub: %v\n", err)
			return 1
		}
		fmt.Fprintf(out, "Profile %d %q is an administrator and there are several profiles: its PIN cannot be left empty. "+
			"This gives it a new PIN (shown below) and signs it out everywhere.\n\n", target.ID, target.Name)
	} else {
		fmt.Fprintf(out, "This clears the PIN of profile %d %q (%s) and signs it out everywhere.\n\n", target.ID, target.Name, target.Role)
	}
	if !confirm(f, in, out) {
		fmt.Fprintln(errw, "dreamhub: not confirmed, nothing changed.")
		return 1
	}
	if !f.force && serviceRuns(f, env) {
		refuseRunning(env, errw)
		return 1
	}
	hash, summary := "", "PIN of a profile cleared from the command line (reset-pin)"
	if newPIN != "" {
		b, err := bcrypt.GenerateFromPassword([]byte(newPIN), bcrypt.DefaultCost)
		if err != nil {
			fmt.Fprintf(errw, "dreamhub: %v\n", err)
			return 1
		}
		hash, summary = string(b), "PIN of an administrator replaced from the command line (reset-pin)"
	}
	if !sameDatabase(dir, seen) {
		fmt.Fprintln(errw, "dreamhub: the database file is not the one that was looked at any more (moved, replaced or removed): nothing was changed. Run the command again.")
		return 1
	}
	st, err := store.Open(dir) // for writing, only now
	if err != nil {
		fmt.Fprintf(errw, "dreamhub: the database cannot be opened: %v\n", err)
		return 1
	}
	defer st.Close()
	saw := store.ProfileState{Name: target.Name, Role: target.Role, PinHash: target.PinHash, Created: target.CreatedAt, Profiles: len(users)}
	if err := st.SetPINChecked(ctx, target.ID, saw, hash, store.ChangeEntry{Action: "profile.pin.reset", Summary: summary, UserID: target.ID}); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			fmt.Fprintln(errw, "dreamhub: the profile is gone.")
		} else if errors.Is(err, store.ErrChanged) {
			fmt.Fprintln(errw, "dreamhub: the profiles changed while the question waited (another change was made): nothing was changed. Run the command again.")
		} else {
			fmt.Fprintf(errw, "dreamhub: %v\n", err)
		}
		return 1
	}
	if newPIN != "" {
		if _, err := fmt.Fprintf(out, "Done. The new PIN of %q is %s. Write it down and change it under Settings → Access & profiles.", target.Name, newPIN); err != nil {
			fmt.Fprintf(errw, "\ndreamhub: the PIN of %q was replaced but the new one could not be shown (%v). Run reset-pin again to get another.\n", target.Name, err)
			return 1
		}
	} else {
		fmt.Fprintf(out, "Done. %q has no PIN now. Set a new one in Settings, if you want one.", target.Name)
	}
	if f.force {
		fmt.Fprint(out, " The service was running: restart it (systemctl restart dreamhub).")
	} else {
		fmt.Fprint(out, " Start the service: systemctl start dreamhub.")
	}
	fmt.Fprintln(out)
	return 0
}

// redactedURL is a URL as it may be logged: a password in it ("http://user:password@box") becomes xxxxx.
func redactedURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		if strings.Contains(raw, "@") { // cannot be read, so cannot be redacted: nothing of it is logged
			return "(a URL that cannot be read, hidden because it may carry a password)"
		}
		return raw
	}
	if u.User == nil {
		if strings.Contains(raw, "@") { // a mistyped address (http:/user:pw@box) parses without a user: not shown as it is
			return "(a URL that cannot be read, hidden because it may carry a password)"
		}
		return raw
	}
	return u.Redacted()
}
