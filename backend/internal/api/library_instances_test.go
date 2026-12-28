package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/box"
	"github.com/antonbier/DreamHub/backend/internal/connector"
	plexmock "github.com/antonbier/DreamHub/backend/internal/plex/mock"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// L3b: the credentials of the media servers live in a table; the routes add,
// change and remove a server through a preview; the keys never show.

type libInstList struct {
	Instances []struct {
		ID    string `json:"id"`
		Slot  string `json:"slot"`
		Kind  string `json:"kind"`
		Name  string `json:"name"`
		Error string `json:"error"`
	} `json:"instances"`
}

func (e *env) libInstances(t *testing.T) libInstList {
	t.Helper()
	var l libInstList
	e.json(t, "GET", "/api/v1/library/instances", "", nil, 200, &l)
	return l
}

// planApply previews through the route, then applies; it returns both answers.
func (e *env) libPlanApply(t *testing.T, path, body string) (planBody, applyBody string) {
	t.Helper()
	resp, b := e.do(t, "POST", path, body, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("plan %s: %d %s", path, resp.StatusCode, b)
	}
	var p planResp
	json.Unmarshal(b, &p)
	resp, a := e.apply(t, p.Plan.ID)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("apply %s: %d %s", path, resp.StatusCode, a)
	}
	return string(b), string(a)
}

func noSecret(t *testing.T, what, text string, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		if strings.Contains(text, s) {
			t.Fatalf("%s shows a key: %s", what, text)
		}
	}
}

// An old installation: the first Plex server is in the settings keys. The
// first read copies it into a row once; the row follows the keys until it is
// changed through the library routes; a removed server is not copied back.
func TestLibraryInstances_LegacySlotIsCopiedOnce(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	connectPlex(t, e)

	l := e.libInstances(t)
	if len(l.Instances) != 1 || l.Instances[0].Slot != "plex" || l.Instances[0].ID != "plex-mock-machine" {
		t.Fatalf("instances: %+v", l)
	}
	rows, _ := e.store.LibraryInstances(ctx)
	if len(rows) != 1 || rows[0].Slot != "plex" || !rows[0].Legacy || rows[0].Secret != plexmock.Token || rows[0].URL != plexmock.URL {
		t.Fatalf("the copy: %+v", rows)
	}

	// Still following the old panel's keys.
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"`+connector.KeyPlexPlayOnBox+`":true}}`, nil, 200, nil)
	var set struct {
		PlayOnBox bool `json:"playOnBox"`
		KeySet    bool `json:"keySet"`
	}
	e.json(t, "GET", "/api/v1/library/instances/plex-mock-machine/settings", "", nil, 200, &set)
	if !set.PlayOnBox || !set.KeySet {
		t.Fatalf("settings of the row: %+v", set)
	}

	// A change through the route ends the following.
	e.libPlanApply(t, "/api/v1/library/instances/plex-mock-machine/plan", `{"op":"edit","name":"Living room"}`)
	e.json(t, "PATCH", "/api/v1/settings", `{"values":{"`+connector.KeyPlexPlayOnBox+`":false}}`, nil, 200, nil)
	e.json(t, "GET", "/api/v1/library/instances/plex/settings", "", nil, 200, &set)
	if !set.PlayOnBox {
		t.Fatalf("the row still follows the keys: %+v", set)
	}
	if row, _, _ := e.store.LibraryInstance(ctx, "plex"); row.Legacy || row.Name != "Living room" {
		t.Fatalf("after the edit: %+v", row)
	}

	// Removed: gone, and not copied back although the keys are still there.
	e.libPlanApply(t, "/api/v1/library/instances/plex/plan", `{"op":"remove"}`)
	if l := e.libInstances(t); len(l.Instances) != 0 {
		t.Fatalf("after removing: %+v", l)
	}
	if rows, _ := e.store.LibraryInstances(ctx); len(rows) != 0 {
		t.Fatalf("copied back: %+v", rows)
	}
	if s, _, _ := e.svc.Secrets(ctx); s[connector.KeyPlexToken] != plexmock.Token {
		t.Fatalf("the old keys must stay for a downgrade")
	}
}

func TestLibraryInstances_AddEditRemove(t *testing.T) {
	ctx := context.Background()
	d := jfDialects[0]
	e := d.env(t)
	e.jellyfin.Alt = []string{"http://jf.example:8096"}
	const other = "a-new-key-9999"

	// Nothing is added by the preview.
	resp, b := e.do(t, "POST", "/api/v1/library/instances/plan", `{"kind":"jellyfin","url":"`+d.url+`/","secret":"`+d.key+`"}`, nil)
	if resp.StatusCode != 200 || len(e.libInstances(t).Instances) != 0 {
		t.Fatalf("preview: %d %s", resp.StatusCode, b)
	}
	noSecret(t, "the preview", string(b), d.key)
	var p planResp
	json.Unmarshal(b, &p)
	if len(p.Plan.Changes) != 1 || p.Plan.Changes[0].Type != "library.instance.add" {
		t.Fatalf("preview: %s", b)
	}
	resp, a := e.apply(t, p.Plan.ID)
	noSecret(t, "the answer of the apply", string(a), d.key)
	l := e.libInstances(t)
	if resp.StatusCode != 200 || len(l.Instances) != 1 || l.Instances[0].ID == "" || l.Instances[0].Kind != "jellyfin" {
		t.Fatalf("added: %d %s %+v", resp.StatusCode, a, l)
	}
	id, slot := l.Instances[0].ID, l.Instances[0].Slot
	if !strings.HasPrefix(slot, "i") || strings.Contains(slot, "-") {
		t.Fatalf("the row key: %q", slot)
	}
	var set struct {
		URL          string   `json:"url"`
		FallbackURLs []string `json:"fallbackUrls"`
		KeySet       bool     `json:"keySet"`
	}
	raw, sb := e.do(t, "GET", "/api/v1/library/instances/"+id+"/settings", "", nil)
	json.Unmarshal(sb, &set)
	noSecret(t, "the settings answer", string(sb), d.key)
	if raw.StatusCode != 200 || set.URL != d.url || !set.KeySet {
		t.Fatalf("settings: %s", sb)
	}

	// The same server at another address: a second address, not a second server.
	pb, _ := e.libPlanApply(t, "/api/v1/library/instances/plan", `{"kind":"jellyfin","url":"http://jf.example:8096","secret":"`+d.key+`"}`)
	if !strings.Contains(pb, "library.instance.addAddress") || !strings.Contains(pb, `"sameServer"`) {
		t.Fatalf("expected the add-address preview: %s", pb)
	}
	if l := e.libInstances(t); len(l.Instances) != 1 {
		t.Fatalf("a second server appeared: %+v", l)
	}
	row, _, _ := e.store.LibraryInstance(ctx, slot)
	if len(row.FallbackURLs) != 1 || row.FallbackURLs[0] != "http://jf.example:8096" {
		t.Fatalf("addresses: %+v", row)
	}
	resp, b = e.do(t, "POST", "/api/v1/library/instances/plan", `{"kind":"jellyfin","url":"http://jf.example:8096","secret":"`+d.key+`"}`, nil)
	if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "library_address_known" {
		t.Fatalf("the same address twice: %d %s", resp.StatusCode, b)
	}

	// Edit: the key is named, not shown; nothing changes before the apply.
	resp, b = e.do(t, "POST", "/api/v1/library/instances/"+id+"/plan", `{"op":"edit","name":"Den","secret":"`+other+`","playOnBox":true}`, nil)
	noSecret(t, "the edit preview", string(b), d.key, other)
	json.Unmarshal(b, &p)
	types := map[string]bool{}
	for _, c := range p.Plan.Changes {
		types[c.Type] = true
	}
	if resp.StatusCode != 200 || !types["library.instance.secret"] || !types["library.instance.set"] {
		t.Fatalf("edit preview: %d %s", resp.StatusCode, b)
	}
	if row, _, _ := e.store.LibraryInstance(ctx, slot); row.Secret != d.key {
		t.Fatalf("the preview changed the key")
	}
	_, a2 := e.apply(t, p.Plan.ID)
	noSecret(t, "the edit answer", string(a2), d.key, other)
	if row, _, _ := e.store.LibraryInstance(ctx, slot); row.Secret != other || row.Name != "Den" || !row.PlayOnBox {
		t.Fatalf("after the edit: %+v", row)
	}
	resp, b = e.do(t, "POST", "/api/v1/library/instances/"+id+"/plan", `{"op":"edit","name":"Den"}`, nil)
	if code, _, _ := errCode(t, b); resp.StatusCode != http.StatusConflict || code != "library_nothing_to_change" {
		t.Fatalf("an edit that changes nothing: %d %s", resp.StatusCode, b)
	}

	// An address that does not answer is a warning, not a refusal.
	resp, b = e.do(t, "POST", "/api/v1/library/instances/"+id+"/plan", `{"op":"edit","url":"http://gone.example:1"}`, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(b), "library.instanceUnreachable") {
		t.Fatalf("unreachable address: %d %s", resp.StatusCode, b)
	}
	// Bad input names the field.
	for _, body := range []string{`{"op":"edit","url":"ftp://x"}`, `{"op":"edit","url":"http://u:p@h/"}`, `{"op":"edit","secret":""}`} {
		resp, b = e.do(t, "POST", "/api/v1/library/instances/"+id+"/plan", body, nil)
		if code, _, _ := errCode(t, b); resp.StatusCode != 400 || code != "library_bad_instance" {
			t.Fatalf("%s: %d %s", body, resp.StatusCode, b)
		}
	}
	// Add: a server that does not answer, and one that refuses the key.
	resp, b = e.do(t, "POST", "/api/v1/library/instances/plan", `{"kind":"jellyfin","url":"http://gone.example:1","secret":"x"}`, nil)
	if code, _, _ := errCode(t, b); resp.StatusCode != 409 || code != "library_offline" {
		t.Fatalf("add unreachable: %d %s", resp.StatusCode, b)
	}
	resp, b = e.do(t, "POST", "/api/v1/library/instances/plan", `{"kind":"nas","url":"http://x","secret":"x"}`, nil)
	if resp.StatusCode != 400 {
		t.Fatalf("unknown kind: %d %s", resp.StatusCode, b)
	}

	// Remove: what the person made stays and is counted.
	user, _ := e.store.EnsureDefaultUser(ctx)
	e.store.SetFavourite(box.With(ctx, "main"), user.ID, store.Favourite{Kind: store.FavLibrary, Key: id + "/abc", Title: "Heat"}, true)
	e.store.DB().Exec(`INSERT INTO library_link (instance_id, item_id, title_key, set_at) VALUES (?, 'x', 'tmdb:1', 1)`, id)
	resp, b = e.do(t, "POST", "/api/v1/library/instances/"+id+"/plan", `{"op":"remove"}`, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(b), "library.instance.dormant") || !strings.Contains(string(b), `"favourites":1`) || !strings.Contains(string(b), `"corrections":1`) {
		t.Fatalf("remove preview: %d %s", resp.StatusCode, b)
	}
	noSecret(t, "the remove preview", string(b), other)
	json.Unmarshal(b, &p)
	if resp, a := e.apply(t, p.Plan.ID); resp.StatusCode != 200 {
		t.Fatalf("remove: %d %s", resp.StatusCode, a)
	}
	if l := e.libInstances(t); len(l.Instances) != 0 {
		t.Fatalf("after removing: %+v", l)
	}
	if favs, links, _ := e.store.LibraryDormant(ctx, id); favs != 1 || links != 1 {
		t.Fatalf("the person's own data must stay: %d %d", favs, links)
	}
	// The server comes back: the same id, the data is there again.
	e.libPlanApply(t, "/api/v1/library/instances/plan", `{"kind":"jellyfin","url":"`+d.url+`","secret":"`+d.key+`"}`)
	if l := e.libInstances(t); len(l.Instances) != 1 || l.Instances[0].ID != id {
		t.Fatalf("re-added: %+v (want %s)", l, id)
	}

	// No key anywhere in the change log.
	_, changes := e.do(t, "GET", "/api/v1/changes?limit=30", "", nil)
	noSecret(t, "the change log", string(changes), d.key, other)
	if !strings.Contains(string(changes), "library.instance.add") {
		t.Fatalf("the change log does not name the change: %s", changes)
	}
}

// Rights: adding and changing servers is a settings.global matter.
func TestLibraryInstances_NeedTheSettingsRight(t *testing.T) {
	ctx := context.Background()
	e := jfDialects[0].env(t)
	admin, _ := e.store.EnsureDefaultUser(ctx)
	admin.PinHash = pinHash(t, "1234")
	e.store.UpdateUser(ctx, admin)
	anna, err := e.store.CreateUser(ctx, store.User{Name: "Anna", Role: store.RoleUser, PinHash: pinHash(t, "5678")})
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Token string `json:"token"`
	}
	e.json(t, "POST", "/api/v1/profiles/"+itoa(anna.ID)+"/session", `{"pin":"5678"}`, nil, 200, &s)
	for _, c := range [][2]string{
		{"POST", "/api/v1/library/instances/plan"},
		{"POST", "/api/v1/library/instances/x/plan"},
		{"GET", "/api/v1/library/instances/x/settings"},
	} {
		resp, b := e.do(t, c[0], c[1], `{"kind":"jellyfin","url":"`+jfDialects[0].url+`","secret":"k"}`, withProfile(s.Token))
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s: %d %s", c[0], c[1], resp.StatusCode, b)
		}
	}
}

// The servers and their keys travel in a sealed backup and come back, and no
// key shows in the preview, the change log or an answer.
func TestLibraryInstances_BackupRoundTrip(t *testing.T) {
	ctx := context.Background()
	d := jfDialects[0]
	src := d.env(t)
	src.libPlanApply(t, "/api/v1/library/instances/plan", `{"kind":"jellyfin","url":"`+d.url+`","secret":"`+d.key+`","name":"Den","userId":"u-1","libraries":["lib-b","lib-a"]}`)
	admin, _ := src.store.EnsureDefaultUser(ctx)
	admin.PinHash = pinHash(t, "1234")
	src.store.UpdateUser(ctx, admin)
	var session struct {
		Token string `json:"token"`
	}
	src.json(t, "POST", "/api/v1/profiles/"+itoa(admin.ID)+"/session", `{"pin":"1234"}`, nil, 200, &session)
	resp, file := src.do(t, "POST", "/api/v1/system/backup", `{"password":"`+backupPW+`","secrets":true}`, withProfile(session.Token))
	if resp.StatusCode != 200 {
		t.Fatalf("backup: %d %s", resp.StatusCode, file)
	}
	noSecret(t, "the sealed file", string(file), d.key, "jf.example")

	dst := d.env(t)
	resp, b := dst.do(t, "POST", "/api/v1/system/backup/restore", withPassword(t, file, backupPW), nil)
	if resp.StatusCode != 200 {
		t.Fatalf("restore: %d %s", resp.StatusCode, b)
	}
	noSecret(t, "the restore preview", string(b), d.key)
	if !strings.Contains(string(b), "secret.library.add") {
		t.Fatalf("the preview does not name the server: %s", b)
	}
	var p restorePreview
	json.Unmarshal(b, &p)
	if resp, a := dst.apply(t, p.Plan.ID); resp.StatusCode != 200 {
		t.Fatalf("apply: %d %s", resp.StatusCode, a)
	} else {
		noSecret(t, "the apply answer", string(a), d.key)
	}
	rows, _ := dst.store.LibraryInstances(ctx)
	if len(rows) != 1 || rows[0].Secret != d.key || rows[0].URL != d.url || rows[0].Name != "Den" || rows[0].UserID != "u-1" ||
		strings.Join(rows[0].Libraries, ",") != "lib-a,lib-b" {
		t.Fatalf("restored rows: %+v", rows)
	}
	// The restore brought the profile's PIN along: sign in again.
	users, _ := dst.store.Users(ctx)
	var in struct {
		Token string `json:"token"`
	}
	dst.json(t, "POST", "/api/v1/profiles/"+itoa(users[0].ID)+"/session", `{"pin":"1234"}`, nil, 200, &in)
	var l libInstList
	dst.json(t, "GET", "/api/v1/library/instances", "", withProfile(in.Token), 200, &l)
	if len(l.Instances) != 1 || l.Instances[0].ID == "" {
		t.Fatalf("the restored server is not an instance: %+v", l)
	}
	// A second restore of the same file changes nothing.
	_, b = dst.do(t, "POST", "/api/v1/system/backup/restore", withPassword(t, file, backupPW), withProfile(in.Token))
	if strings.Contains(string(b), "secret.library") {
		t.Fatalf("a second restore offers the server again: %s", b)
	}
	_, changes := dst.do(t, "GET", "/api/v1/changes?limit=30", "", withProfile(in.Token))
	noSecret(t, "the change log", string(changes), d.key)
}

// The Plex code sign-in ends in the add preview, with no token in any
// answer; signing in again to a server that is there changes its key only.
func TestLibraryInstances_PlexSignIn(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	resp, b := e.do(t, "POST", "/api/v1/library/signin/plex", "", nil)
	if resp.StatusCode != 200 || !strings.Contains(string(b), `"code":"DH42"`) {
		t.Fatalf("start: %d %s", resp.StatusCode, b)
	}
	_, b = e.do(t, "GET", "/api/v1/library/signin/plex/4711", "", nil)
	if !strings.Contains(string(b), `"state":"waiting"`) {
		t.Fatalf("waiting: %s", b)
	}
	_, b = e.do(t, "GET", "/api/v1/library/signin/plex/4711", "", nil)
	if !strings.Contains(string(b), `"state":"linked"`) || strings.Contains(string(b), plexmock.Token) {
		t.Fatalf("linked, and never a token: %s", b)
	}
	// A wrong server at the address, then the right one.
	resp, b = e.do(t, "POST", "/api/v1/library/signin/plex/4711/plan", `{"serverId":"nope","url":"`+plexmock.URL+`"}`, nil)
	if resp.StatusCode != 400 {
		t.Fatalf("unknown server: %d %s", resp.StatusCode, b)
	}
	resp, b = e.do(t, "POST", "/api/v1/library/signin/plex/4711/plan", `{"serverId":"mock-machine","url":"`+plexmock.URL+`"}`, nil)
	noSecret(t, "the plan", string(b), plexmock.Token)
	var p planResp
	json.Unmarshal(b, &p)
	if resp.StatusCode != 200 || len(p.Plan.Changes) != 1 || p.Plan.Changes[0].Type != "library.instance.add" {
		t.Fatalf("plan: %d %s", resp.StatusCode, b)
	}
	if rows, _ := e.store.LibraryInstances(ctx); len(rows) != 0 {
		t.Fatal("the preview wrote a server")
	}
	if resp, a := e.apply(t, p.Plan.ID); resp.StatusCode != 200 {
		t.Fatalf("apply: %d %s", resp.StatusCode, a)
	}
	l := e.libInstances(t)
	if len(l.Instances) != 1 || l.Instances[0].ID != "plex-mock-machine" {
		t.Fatalf("instances: %+v", l)
	}
	rows, _ := e.store.LibraryInstances(ctx)
	if rows[0].Secret != plexmock.Token || rows[0].Name == "" {
		t.Fatalf("the row: %+v", rows[0])
	}
	// Sync now answers at once and indexes in the background.
	resp, b = e.do(t, "POST", "/api/v1/library/instances/plex-mock-machine/sync", "", nil)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("sync: %d %s", resp.StatusCode, b)
	}
	e.waitIndexed(t, "plex-mock-machine")
}

func TestLibraryInstances_JellyfinAccounts(t *testing.T) {
	d := jfDialects[0]
	e := d.env(t)
	resp, b := e.do(t, "POST", "/api/v1/library/signin/accounts", `{"kind":"jellyfin","url":"`+d.url+`","secret":"`+d.key+`"}`, nil)
	noSecret(t, "the accounts answer", string(b), d.key)
	var out struct {
		Accounts []struct{ ID, Name string } `json:"accounts"`
		Dialect  string                      `json:"dialect"`
	}
	json.Unmarshal(b, &out)
	if resp.StatusCode != 200 || len(out.Accounts) != 2 || out.Dialect != "jellyfin" {
		t.Fatalf("accounts: %d %s", resp.StatusCode, b)
	}
	resp, b = e.do(t, "POST", "/api/v1/library/signin/accounts", `{"kind":"jellyfin","url":"`+d.url+`","secret":"wrong"}`, nil)
	if code, _, _ := errCode(t, b); resp.StatusCode != 409 && resp.StatusCode != 502 || code == "" {
		t.Fatalf("wrong key: %d %s", resp.StatusCode, b)
	}
	// Add with the chosen account, then the stored key lists them again.
	e.libPlanApply(t, "/api/v1/library/instances/plan", `{"kind":"jellyfin","url":"`+d.url+`","secret":"`+d.key+`","userId":"`+out.Accounts[1].ID+`"}`)
	id := e.libInstances(t).Instances[0].ID
	resp, b = e.do(t, "POST", "/api/v1/library/instances/"+id+"/accounts", "", nil)
	if resp.StatusCode != 200 || !strings.Contains(string(b), out.Accounts[0].ID) {
		t.Fatalf("accounts of the instance: %d %s", resp.StatusCode, b)
	}
	// Plex has no account to choose.
	e2 := newEnv(t)
	resp, _ = e2.do(t, "POST", "/api/v1/library/signin/accounts", `{"kind":"plex","url":"`+plexmock.URL+`","secret":"x"}`, nil)
	if resp.StatusCode != 409 {
		t.Fatalf("plex accounts: %d", resp.StatusCode)
	}
}
