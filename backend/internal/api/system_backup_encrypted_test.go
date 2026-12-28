package api_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/settings"
)

// Takeover T2 (docs/archive/PLAN_TAKEOVER.md): a backup sealed with a password —
// downloaded, stored and restored — and the plain files as before.

const backupPW = "a long household password"

// sealedBackup downloads the current state sealed with pw.
func sealedBackup(t *testing.T, e *env, pw string) []byte {
	t.Helper()
	resp, b := e.do(t, "POST", "/api/v1/system/backup", `{"password":"`+pw+`"}`, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sealed download: %d %s", resp.StatusCode, b)
	}
	return b
}

// withPassword puts pw into a sealed file's JSON, as the upload carries it.
func withPassword(t *testing.T, file []byte, pw string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(file, &m); err != nil {
		t.Fatal(err)
	}
	if pw != "" {
		m["password"] = pw
	}
	out, _ := json.Marshal(m)
	return string(out)
}

func TestSystemBackup_SealedRoundTrip(t *testing.T) {
	e := newEnv(t)
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"`+settings.KeyLanguage+`":"it"}}`, nil)
	file := sealedBackup(t, e, backupPW)

	var head struct {
		Version   int             `json:"version"`
		Settings  json.RawMessage `json:"settings"`
		Encrypted struct {
			KDF        string `json:"kdf"`
			MemoryKiB  int    `json:"memoryKiB"`
			Ciphertext string `json:"ciphertext"`
		} `json:"encrypted"`
	}
	if err := json.Unmarshal(file, &head); err != nil {
		t.Fatal(err)
	}
	if head.Version != 2 || head.Settings != nil || head.Encrypted.KDF != "argon2id" || head.Encrypted.Ciphertext == "" {
		t.Fatalf("not a sealed v2 file: %s", file)
	}
	if strings.Contains(string(file), settings.KeyLanguage) || strings.Contains(string(file), backupPW) {
		t.Fatalf("the sealed file shows its content or the password: %s", file)
	}

	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"`+settings.KeyLanguage+`":"en"}}`, nil)
	resp, b := e.do(t, "POST", "/api/v1/system/backup/restore", withPassword(t, file, backupPW), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("restore: %d %s", resp.StatusCode, b)
	}
	if strings.Contains(string(b), backupPW) {
		t.Fatalf("the plan shows the password: %s", b)
	}
	var p restorePreview
	json.Unmarshal(b, &p)
	if !hasChange(p, settings.KeyLanguage) {
		t.Fatalf("no language change: %s", b)
	}
	if got := applyTakeover(t, e, p); got[settings.KeyLanguage] != "it" {
		t.Fatalf("language after restore: %v", got[settings.KeyLanguage])
	}

	_, log := e.do(t, "GET", "/api/v1/changes?limit=5", "", nil)
	if strings.Contains(string(log), backupPW) || !strings.Contains(string(log), `"encrypted":true`) {
		t.Fatalf("change log: %s", log)
	}
}

func TestSystemBackup_SealedRefusals(t *testing.T) {
	e := newEnv(t)
	file := sealedBackup(t, e, backupPW)

	cases := []struct {
		name, body, code string
	}{
		{"no password", withPassword(t, file, ""), "backup_password_required"},
		{"wrong password", withPassword(t, file, backupPW+"!"), "backup_password_wrong"},
	}
	// A changed ciphertext answers like a wrong password: no more detail.
	var m map[string]any
	enc := func() map[string]any {
		m = nil
		json.Unmarshal(file, &m)
		return m["encrypted"].(map[string]any)
	}
	ct := enc()["ciphertext"].(string)
	flip := "A"
	if ct[0] == 'A' {
		flip = "B"
	}
	enc()["ciphertext"] = flip + ct[1:]
	tampered, _ := json.Marshal(m)
	cases = append(cases, struct{ name, body, code string }{"tampered", withPassword(t, tampered, backupPW), "backup_password_wrong"})

	// A hostile envelope asking Argon2id for 4 GiB is refused before any
	// work starts.
	enc()["memoryKiB"] = 4 << 20
	hostile, _ := json.Marshal(m)
	cases = append(cases, struct{ name, body, code string }{"hostile parameters", withPassword(t, hostile, backupPW), "invalid_backup"})

	// A sealed file must not carry readable settings beside the envelope.
	mixed := withPassword(t, file, backupPW)
	mixed = strings.Replace(mixed, `"version":2`, `"version":2,"settings":{"general.language":"it"}`, 1)
	cases = append(cases, struct{ name, body, code string }{"settings beside the envelope", mixed, "invalid_backup"})
	cases = append(cases, struct{ name, body, code string }{"future version", `{"version":3,"settings":{},"dashboard":{"tiles":[]}}`, "invalid_backup"})

	for _, c := range cases {
		start := time.Now()
		resp, b := e.do(t, "POST", "/api/v1/system/backup/restore", c.body, nil)
		if resp.StatusCode != http.StatusBadRequest || errorCode(b) != c.code {
			t.Errorf("%s: %d %s", c.name, resp.StatusCode, b)
		}
		if strings.Contains(string(b), backupPW) {
			t.Errorf("%s: the answer shows the password", c.name)
		}
		if c.name == "hostile parameters" && time.Since(start) > 2*time.Second {
			t.Errorf("hostile envelope took %v", time.Since(start))
		}
	}

	if resp, b := e.do(t, "POST", "/api/v1/system/backup", `{"password":"elevenchars"}`, nil); resp.StatusCode != http.StatusBadRequest || errorCode(b) != "backup_password_short" {
		t.Errorf("short password: %d %s", resp.StatusCode, b)
	}
	if resp, _ := e.do(t, "POST", "/api/v1/system/backup", ``, nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("no body: %d", resp.StatusCode)
	}
}

// The plain download stays a version 1 file an older DreamHub restores, and a
// version 1 file restores here as it always did.
func TestSystemBackup_PlainStaysVersion1(t *testing.T) {
	e := newEnv(t)
	_, b := e.do(t, "GET", "/api/v1/system/backup", "", nil)
	var head struct {
		Version   int `json:"version"`
		Encrypted any `json:"encrypted"`
	}
	json.Unmarshal(b, &head)
	if head.Version != 1 || head.Encrypted != nil {
		t.Fatalf("plain download: %s", b)
	}
	if resp, rb := e.do(t, "POST", "/api/v1/system/backup/restore", string(b), nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("plain restore: %d %s", resp.StatusCode, rb)
	}
	// A password beside a plain file is no reason to refuse it.
	if resp, rb := e.do(t, "POST", "/api/v1/system/backup/restore", withPassword(t, b, backupPW), nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("plain restore with a password: %d %s", resp.StatusCode, rb)
	}
}

func TestSystemBackup_SealedOnTheBox(t *testing.T) {
	e := newEnv(t)
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"`+settings.KeyLanguage+`":"de"}}`, nil)
	var saved struct{ File struct{ Name string } }
	e.json(t, "POST", "/api/v1/system/backup/save", `{"password":"`+backupPW+`"}`, nil, 200, &saved)
	data, err := os.ReadFile(filepath.Join(e.backupDir, saved.File.Name))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"encrypted"`) || strings.Contains(string(data), settings.KeyLanguage) {
		t.Fatalf("stored file is not sealed: %s", data)
	}
	e.do(t, "PATCH", "/api/v1/settings", `{"values":{"`+settings.KeyLanguage+`":"en"}}`, nil)

	path := "/api/v1/system/backup/files/" + saved.File.Name + "/restore"
	if resp, b := e.do(t, "POST", path, "", nil); resp.StatusCode != http.StatusBadRequest || errorCode(b) != "backup_password_required" {
		t.Fatalf("no password: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do(t, "POST", path, `{"password":"not the right one"}`, nil); resp.StatusCode != http.StatusBadRequest || errorCode(b) != "backup_password_wrong" {
		t.Fatalf("wrong password: %d %s", resp.StatusCode, b)
	}
	var p restorePreview
	e.json(t, "POST", path, `{"password":"`+backupPW+`"}`, nil, 200, &p)
	if !hasChange(p, settings.KeyLanguage) {
		t.Fatalf("stored sealed restore changes nothing: %+v", p)
	}
	// A short password is refused before anything is written.
	if resp, b := e.do(t, "POST", "/api/v1/system/backup/save", `{"password":"short"}`, nil); resp.StatusCode != http.StatusBadRequest || errorCode(b) != "backup_password_short" {
		t.Fatalf("short: %d %s", resp.StatusCode, b)
	}
}
