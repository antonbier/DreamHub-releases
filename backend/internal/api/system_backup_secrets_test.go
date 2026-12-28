package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/antonbier/DreamHub/backend/internal/backupcrypt"
	"github.com/antonbier/DreamHub/backend/internal/connector"
	"github.com/antonbier/DreamHub/backend/internal/iptvprovider"
	"github.com/antonbier/DreamHub/backend/internal/localca"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Takeover T3 (docs/archive/PLAN_TAKEOVER.md): the secrets part of a sealed backup —
// secret settings, password hashes, profiles with PIN hashes, IPTV logins and
// the CA — goes from one installation to another, and no value shows in a
// preview, the change log or the log.

const (
	tmdbSecret   = "tmdb-secret-value-1111"
	plexSecret   = "plex-secret-value-2222"
	wcSecret     = "webcontrol-secret-3333"
	xtreamSecret = "xtream-password-4444"
)

// syncBuffer is a log sink the server's goroutines may write to.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// tlsHolder is a ready certificate authority of its own.
func tlsHolder(t *testing.T, host string) *localca.Holder {
	t.Helper()
	a, err := localca.Open(localca.Options{
		Dir: t.TempDir(), Hostname: host,
		Addrs: func() []net.IP { return []net.IP{net.ParseIP("192.168.1.20")} },
		Now:   func() time.Time { return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	h := &localca.Holder{Port: "8766"}
	h.Set(a)
	return h
}

// envWith builds an environment with its own CA (nil: HTTPS off) and log.
func envWith(t *testing.T, tls *localca.Holder, log *syncBuffer) *env {
	t.Helper()
	testTLS = tls
	if log != nil {
		testLog = log
	}
	defer func() { testTLS, testLog = nil, nil }()
	return newEnv(t)
}

func pinHash(t *testing.T, pin string) string {
	t.Helper()
	h, err := bcrypt.GenerateFromPassword([]byte(pin), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return string(h)
}

// sealInner seals a hand-made inner backup file, as a hostile or odd file
// would arrive.
func sealInner(t *testing.T, inner string) string {
	t.Helper()
	env, err := backupcrypt.Seal([]byte(inner), backupPW)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(map[string]any{"version": 2, "exportedAt": "2026-11-10T10:00:00Z", "encrypted": env, "password": backupPW})
	return string(out)
}

func TestSystemBackup_SecretsTakeover(t *testing.T) {
	ctx := context.Background()
	log := &syncBuffer{}
	srcCA := tlsHolder(t, "dm920")
	src := envWith(t, srcCA, log)

	// The box: secrets, a password, two profiles with PINs, an Xtream login.
	src.do(t, "PATCH", "/api/v1/settings", `{"values":{"`+connector.KeyTMDBAPIKey+`":"`+tmdbSecret+`","`+
		connector.KeyPlexToken+`":"`+plexSecret+`","`+connector.KeyWebControlPassword+`":"`+wcSecret+`",`+
		`"auth.username":"alice","auth.password":"correct horse battery"}}`, nil)
	admin, err := src.store.EnsureDefaultUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	admin.PinHash, admin.Color = pinHash(t, "1234"), "teal"
	if err := src.store.UpdateUser(ctx, admin); err != nil {
		t.Fatal(err)
	}
	if _, err := src.store.CreateUser(ctx, store.User{Name: "Anna", Role: store.RoleUser, PinHash: pinHash(t, "5678"), Color: "green", Simple: true}); err != nil {
		t.Fatal(err)
	}
	xc := iptvprovider.XtreamConfig{Host: "http://tv.example.lan", Username: "anna", Password: xtreamSecret}
	if _, err := src.store.SaveIPTVProvider(ctx, store.IPTVProvider{Kind: iptvprovider.KindXtream, Name: "My TV", DisplayURL: xc.Host, Config: xc.JSON()}); err != nil {
		t.Fatal(err)
	}
	var session struct {
		Token string `json:"token"`
	}
	src.json(t, "POST", "/api/v1/profiles/"+itoa(admin.ID)+"/session", `{"pin":"1234"}`, nil, 200, &session)

	resp, file := src.do(t, "POST", "/api/v1/system/backup", `{"password":"`+backupPW+`","secrets":true,"ca":true}`, withProfile(session.Token))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sealed download with secrets: %d %s", resp.StatusCode, file)
	}
	for _, v := range []string{tmdbSecret, plexSecret, xtreamSecret, "PRIVATE KEY", `"Anna"`} {
		if strings.Contains(string(file), v) {
			t.Fatalf("the sealed file shows %q", v)
		}
	}

	// The container: its own CA, one admin without a PIN.
	dstCA := tlsHolder(t, "unraid")
	dst := envWith(t, dstCA, log)
	resp, b := dst.do(t, "POST", "/api/v1/system/backup/restore", withPassword(t, file, backupPW), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("restore: %d %s", resp.StatusCode, b)
	}
	for _, v := range []string{tmdbSecret, plexSecret, wcSecret, xtreamSecret, "PRIVATE", "$2a$", backupPW} {
		if strings.Contains(string(b), v) {
			t.Fatalf("the preview shows %q: %s", v, b)
		}
	}
	var p restorePreview
	json.Unmarshal(b, &p)
	want := map[string]bool{
		"secret.setting." + connector.KeyTMDBAPIKey: false, "secret.setting." + connector.KeyPlexToken: false,
		"secret.password.auth.password": false, "secret.profile.replace": false, "secret.profile.add": false,
		"secret.iptv.add": false, "secret.ca": false,
	}
	for _, c := range p.Plan.Changes {
		if _, ok := want[c.Type]; ok {
			want[c.Type] = true
		}
		if c.Type == "secret.setting."+connector.KeyWebControlPassword {
			t.Errorf("the box's WebControl login must not come along")
		}
	}
	for k, seen := range want {
		if !seen {
			t.Errorf("no %s in the preview: %s", k, b)
		}
	}
	hasWarning := false
	for _, w := range p.Plan.Warnings {
		hasWarning = hasWarning || w.Code == "backup.caReplaced"
	}
	if !hasWarning {
		t.Errorf("no warning that devices must trust the new CA: %s", b)
	}
	if resp, b := dst.do(t, "POST", "/api/v1/plans/"+p.Plan.ID+"/apply", "", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("apply: %d %s", resp.StatusCode, b)
	}

	// Secrets and the password hash as they were, nothing re-hashed; the
	// WebControl login not taken.
	_, srcHashes, _ := src.svc.Secrets(ctx)
	dstSecrets, dstHashes, _ := dst.svc.Secrets(ctx)
	if dstSecrets[connector.KeyTMDBAPIKey] != tmdbSecret || dstSecrets[connector.KeyPlexToken] != plexSecret {
		t.Errorf("secrets not restored")
	}
	if dstSecrets[connector.KeyWebControlPassword] == wcSecret {
		t.Errorf("the WebControl login came along")
	}
	if dstHashes["auth.password"] == "" || dstHashes["auth.password"] != srcHashes["auth.password"] {
		t.Errorf("password hash not taken as it was")
	}
	if dst.svc.AuthConfig().PasswordHash != srcHashes["auth.password"] {
		t.Errorf("the sign-in does not use the restored password yet")
	}

	// Profiles: the admin took the box's PIN and colour, Anna was added.
	users, _ := dst.store.Users(ctx)
	if len(users) != 2 {
		t.Fatalf("profiles: %+v", users)
	}
	for _, u := range users {
		switch u.Name {
		case store.DefaultAdminName:
			if u.Role != store.RoleAdmin || u.Color != "teal" || bcrypt.CompareHashAndPassword([]byte(u.PinHash), []byte("1234")) != nil {
				t.Errorf("admin: %+v", u)
			}
		case "Anna":
			if u.Role != store.RoleUser || !u.Simple || u.Color != "green" || bcrypt.CompareHashAndPassword([]byte(u.PinHash), []byte("5678")) != nil {
				t.Errorf("Anna: %+v", u)
			}
		default:
			t.Errorf("unexpected profile %q", u.Name)
		}
	}
	// One signs in on the container as on the box.
	var anna struct {
		Token string `json:"token"`
	}
	for _, u := range users {
		if u.Name == "Anna" {
			dst.json(t, "POST", "/api/v1/profiles/"+itoa(u.ID)+"/session", `{"pin":"5678"}`, nil, 200, &anna)
		}
	}

	// The IPTV login.
	provs, _ := dst.store.IPTVProviders(ctx)
	if len(provs) != 1 {
		t.Fatalf("providers: %+v", provs)
	}
	full, _ := dst.store.IPTVProvider(ctx, provs[0].ID)
	if got, err := iptvprovider.ParseXtreamConfig(full.Config); err != nil || got.Password != xtreamSecret || got.Username != "anna" {
		t.Errorf("Xtream login: %v %+v", err, got)
	}

	// The CA: the box's, with a leaf for the container's own names.
	if dstCA.Get().Info().Fingerprint != srcCA.Get().Info().Fingerprint {
		t.Errorf("CA not taken over")
	}
	if names := dstCA.Get().Info().Names; len(names) != 1 || names[0] != "unraid.local" {
		t.Errorf("leaf names: %v", names)
	}

	// The change log names, never values.
	var adminSession struct {
		Token string `json:"token"`
	}
	for _, u := range users {
		if u.Name == store.DefaultAdminName {
			dst.json(t, "POST", "/api/v1/profiles/"+itoa(u.ID)+"/session", `{"pin":"1234"}`, nil, 200, &adminSession)
		}
	}
	_, changes := dst.do(t, "GET", "/api/v1/changes?limit=5", "", withProfile(adminSession.Token))
	if !strings.Contains(string(changes), `"profilesAdded":["Anna"]`) || !strings.Contains(string(changes), connector.KeyTMDBAPIKey) {
		t.Errorf("change log does not name what came along: %s", changes)
	}
	logged := log.String()
	for _, v := range []string{tmdbSecret, plexSecret, wcSecret, xtreamSecret, "PRIVATE", "$2a$", backupPW} {
		if strings.Contains(string(changes), v) {
			t.Errorf("the change log shows %q", v)
		}
		if strings.Contains(logged, v) {
			t.Errorf("the log shows %q", v)
		}
	}
	if logged == "" {
		t.Errorf("no log output captured; the check above would prove nothing")
	}
}

func TestSystemBackup_SecretsRefusals(t *testing.T) {
	e := newEnv(t)

	// Secrets never in a plain file, neither written nor read.
	resp, b := e.do(t, "POST", "/api/v1/system/backup/save", `{"secrets":true}`, nil)
	if resp.StatusCode != http.StatusBadRequest || errorCode(b) != "backup_password_required" {
		t.Errorf("secrets without a password: %d %s", resp.StatusCode, b)
	}
	resp, b = e.do(t, "POST", "/api/v1/system/backup/restore",
		`{"version":2,"settings":{},"dashboard":{"tiles":[]},"secrets":{"settings":{"`+connector.KeyTMDBAPIKey+`":"x"}}}`, nil)
	if resp.StatusCode != http.StatusBadRequest || errorCode(b) != "invalid_backup" {
		t.Errorf("a plain file with secrets: %d %s", resp.StatusCode, b)
	}

	// No CA where HTTPS is off.
	resp, b = e.do(t, "POST", "/api/v1/system/backup", `{"password":"`+backupPW+`","ca":true}`, nil)
	if resp.StatusCode != http.StatusConflict || errorCode(b) != "backup_ca_unavailable" {
		t.Errorf("CA with HTTPS off: %d %s", resp.StatusCode, b)
	}

	// A token — a paired hub's peer token is one — gets no secrets, only
	// the sealed backup without them.
	_, b = e.do(t, "POST", "/api/v1/tokens", `{"name":"Hub: unraid"}`, nil)
	var tok struct {
		Token string `json:"token"`
	}
	json.Unmarshal(b, &tok)
	bearer := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok.Token) }
	resp, b = e.do(t, "POST", "/api/v1/system/backup", `{"password":"`+backupPW+`","secrets":true}`, bearer)
	if resp.StatusCode != http.StatusForbidden || errorCode(b) != "backup_secrets_token" {
		t.Errorf("secrets for a token: %d %s", resp.StatusCode, b)
	}
	resp, b = e.do(t, "POST", "/api/v1/system/backup/save", `{"password":"`+backupPW+`","secrets":true}`, bearer)
	if resp.StatusCode != http.StatusForbidden || errorCode(b) != "backup_secrets_token" {
		t.Errorf("stored secrets for a token: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do(t, "POST", "/api/v1/system/backup", `{"password":"`+backupPW+`"}`, bearer); resp.StatusCode != http.StatusOK {
		t.Errorf("a sealed backup without secrets for a token: %d %s", resp.StatusCode, b)
	}

	// A restore that would leave no administrator, or an administrator
	// without a PIN beside other profiles, is refused before any plan.
	cases := []struct{ name, profiles, code string }{
		{"no admin", `[{"name":"admin","role":"user"}]`, "restore_no_admin"},
		{"admin without PIN", `[{"name":"Anna","role":"admin"}]`, "restore_admin_pin_required"},
	}
	for _, c := range cases {
		inner := `{"version":2,"settings":{},"dashboard":{"tiles":[]},"secrets":{"profiles":` + c.profiles + `}}`
		resp, b := e.do(t, "POST", "/api/v1/system/backup/restore", sealInner(t, inner), nil)
		if resp.StatusCode != http.StatusConflict || errorCode(b) != c.code {
			t.Errorf("%s: %d %s", c.name, resp.StatusCode, b)
		}
	}
	if users, _ := e.store.Users(context.Background()); len(users) != 1 || users[0].Role != store.RoleAdmin {
		t.Errorf("profiles changed by a refused restore: %+v", users)
	}

	// What does not fit is left out, not written: a password that is no
	// hash, a setting that is not secret, a broken profile, an unknown kind.
	inner := `{"version":2,"settings":{},"dashboard":{"tiles":[]},"secrets":{` +
		`"passwords":{"auth.password":"plain text"},"settings":{"general.language":"it"},` +
		`"profiles":[{"name":"","role":"admin"},{"name":"Bad","role":"root"},{"name":"Pin","role":"user","pinHash":"1234"}],` +
		`"iptv":[{"kind":"file","name":"F","displayUrl":"","config":"{}"},{"kind":"xtream","name":"X","displayUrl":"h","config":"{}"}]}}`
	resp, b = e.do(t, "POST", "/api/v1/system/backup/restore", sealInner(t, inner), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("odd file: %d %s", resp.StatusCode, b)
	}
	var p restorePreview
	json.Unmarshal(b, &p)
	for _, c := range p.Plan.Changes {
		if strings.HasPrefix(c.Type, "secret.") {
			t.Errorf("unexpected change %s: %s", c.Type, b)
		}
	}

	// A CA in a file onto an installation without HTTPS: named, not taken.
	srcCA := tlsHolder(t, "dm920")
	crt, key, _ := srcCA.Get().Export()
	caJSON, _ := json.Marshal(map[string]string{"cert": string(crt), "key": string(key)})
	inner = `{"version":2,"settings":{},"dashboard":{"tiles":[]},"secrets":{"ca":` + string(caJSON) + `}}`
	resp, b = e.do(t, "POST", "/api/v1/system/backup/restore", sealInner(t, inner), nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), `"backup.caSkipped"`) || strings.Contains(string(b), "PRIVATE") {
		t.Errorf("CA without HTTPS: %d %s", resp.StatusCode, b)
	}
}
