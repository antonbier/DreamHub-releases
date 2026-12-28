package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// What `dreamhub reset-pin` / `reset-auth` (cmd/dreamhub/cli.go) need from the store.

func TestSetPIN_ChangesThePINEndsItsSessionsAndLogsInOneStep(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	u, _ := s.CreateUser(ctx, User{Name: "Rowan", Role: RoleAdmin, PinHash: "old"})
	other, _ := s.CreateUser(ctx, User{Name: "Anna", Role: RoleUser, PinHash: "x"})
	s.CreateProfileSession(ctx, u.ID, "t1")
	s.CreateProfileSession(ctx, other.ID, "t2")
	if err := s.SetPIN(ctx, u.ID, "", ChangeEntry{Action: "profile.pin.reset", Summary: "cleared", UserID: u.ID}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.User(ctx, u.ID); got.HasPin() {
		t.Error("the PIN is still set")
	}
	if _, _, err := s.ProfileSessionUser(ctx, "t1"); err == nil {
		t.Error("the session survived")
	}
	if _, _, err := s.ProfileSessionUser(ctx, "t2"); err != nil {
		t.Error("another profile's session was ended")
	}
	if got, _ := s.User(ctx, other.ID); !got.HasPin() {
		t.Error("another profile's PIN changed")
	}
	entries, _ := s.Changes(ctx, 5)
	if len(entries) == 0 || entries[0].Action != "profile.pin.reset" {
		t.Errorf("no change log entry: %v", entries)
	}
}

func TestSetPIN_ChangesNothingElseOfTheProfile(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	u, _ := s.CreateUser(ctx, User{Name: "Anna", Role: RoleUser, PinHash: "old", Color: "red"})
	// the profile is edited elsewhere (a running service) after the CLI looked at it
	u.Role = RoleAdmin
	u.Color = "blue"
	if err := s.UpdateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPIN(ctx, u.ID, "", ChangeEntry{Action: "profile.pin.reset", Summary: "cleared"}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.User(ctx, u.ID)
	if got.Role != RoleAdmin || got.Color != "blue" {
		t.Fatalf("an older copy overwrote the profile: %+v", got)
	}
}

func TestSetPIN_UnknownProfile(t *testing.T) {
	s, _ := openTemp(t)
	if err := s.SetPIN(context.Background(), 99, "", ChangeEntry{Action: "x", Summary: "x"}); err == nil {
		t.Fatal("an unknown profile was accepted")
	}
}

func TestInspectSchema_ReadsWithoutChangingAnything(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	path := filepath.Join(dir, FileName)
	before, _ := os.ReadFile(path)
	have, want, err := InspectSchema(dir)
	if err != nil || have != want || want == 0 {
		t.Fatalf("have %d want %d err %v", have, want, err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("inspecting changed the file")
	}
}

func TestInspectSchema_AnOlderOrEmptyDatabaseIsReportedNotMigrated(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, FileName), nil, 0o600) // an empty file
	have, want, err := InspectSchema(dir)
	if err != nil || have >= want {
		t.Fatalf("have %d want %d err %v", have, want, err)
	}
	if fi, _ := os.Stat(filepath.Join(dir, FileName)); fi.Size() != 0 {
		t.Fatal("the empty file was written to")
	}
	if _, err := os.Stat(filepath.Join(dir, FileName+"-wal")); err == nil {
		t.Fatal("a journal file was created")
	}
}

func TestUnsafeFolderName(t *testing.T) {
	for _, d := range []string{"/data/a%20b", "/data/a?b", "/data/a#b"} {
		if !UnsafeFolderName(d) {
			t.Errorf("%s is read specially by SQLite", d)
		}
	}
	if UnsafeFolderName("/data/dreamhub") || UnsafeFolderName("/var/lib/my dreamhub") {
		t.Error("an ordinary folder was refused")
	}
}

func TestOpenReadOnly_ReadsAndChangesNothing(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	s.CreateUser(context.Background(), User{Name: "Anna", Role: RoleAdmin})
	s.Close()
	path := filepath.Join(dir, FileName)
	os.Chmod(path, 0o640)
	before, _ := os.ReadFile(path)
	ro, err := OpenReadOnly(dir)
	if err != nil {
		t.Fatal(err)
	}
	users, err := ro.Users(context.Background())
	if err != nil || len(users) != 1 {
		t.Fatalf("%v %v", users, err)
	}
	if err := ro.SetPIN(context.Background(), users[0].ID, "x", ChangeEntry{Action: "a", Summary: "b"}); err == nil {
		t.Fatal("a write went through a read-only store")
	}
	ro.Close()
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("the file changed")
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o640 {
		t.Fatalf("permissions changed to %v", fi.Mode().Perm())
	}
	if _, err := OpenReadOnly(filepath.Join(dir, "nothing")); err == nil {
		t.Fatal("a missing database was opened")
	}
}

func TestInspectSchema_CreatesNoLogFiles(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	s.Close()
	before, _ := os.ReadDir(dir)
	InspectSchema(dir)
	after, _ := os.ReadDir(dir)
	if len(before) != len(after) {
		t.Fatalf("files: %d -> %d", len(before), len(after))
	}
}

func TestSetPINChecked_RefusesAProfileThatChangedAfterTheLook(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	v, _ := s.CreateUser(ctx, User{Name: "Anna", Role: RoleUser, PinHash: "p"})
	saw := ProfileState{Name: "Anna", Role: RoleUser, PinHash: "p", Created: v.CreatedAt, Profiles: 1}
	// promoted to administrator in the meantime (and a second profile exists)
	v.Role = RoleAdmin
	s.UpdateUser(ctx, v)
	if err := s.SetPINChecked(ctx, v.ID, saw, "", ChangeEntry{Action: "x", Summary: "x"}); !errors.Is(err, ErrChanged) {
		t.Fatalf("want ErrChanged, got %v", err)
	}
	if got, _ := s.User(ctx, v.ID); !got.HasPin() {
		t.Fatal("the PIN was cleared")
	}
}

func TestSetPINChecked_ADeletedAndReusedIdIsNotTheSameProfile(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	a, _ := s.CreateUser(ctx, User{Name: "Anna", Role: RoleUser, PinHash: "p"})
	s.CreateUser(ctx, User{Name: "Keep", Role: RoleAdmin, PinHash: "k"})
	saw := ProfileState{Name: "Anna", Role: RoleUser, PinHash: "p", Created: a.CreatedAt, Profiles: 2}
	s.DeleteUser(ctx, a.ID)
	b, _ := s.CreateUser(ctx, User{Name: "Boss", Role: RoleAdmin, PinHash: "b"})
	if err := s.SetPINChecked(ctx, b.ID, saw, "", ChangeEntry{Action: "x", Summary: "x"}); !errors.Is(err, ErrChanged) {
		t.Fatalf("want ErrChanged, got %v", err)
	}
}

func TestSetPINChecked_AnAdministratorAmongSeveralIsNeverLeftWithoutAPIN(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	a, _ := s.CreateUser(ctx, User{Name: "Boss", Role: RoleAdmin, PinHash: "b"})
	s.CreateUser(ctx, User{Name: "Anna", Role: RoleUser, PinHash: "p"})
	saw := ProfileState{Name: "Boss", Role: RoleAdmin, PinHash: "b", Created: a.CreatedAt, Profiles: 2}
	if err := s.SetPINChecked(ctx, a.ID, saw, "", ChangeEntry{Action: "x", Summary: "x"}); !errors.Is(err, ErrChanged) {
		t.Fatalf("an empty PIN for the administrator was accepted: %v", err)
	}
	if err := s.SetPINChecked(ctx, a.ID, saw, "newhash", ChangeEntry{Action: "x", Summary: "x"}); err != nil {
		t.Fatal(err)
	}
}

func TestInspectSchema_SeesAWriteTheLogHoldsAndHasNotWrittenBack(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close() // still open: the committed schema may sit in the -wal file
	have, want, err := InspectSchema(dir)
	if err != nil || have != want {
		t.Fatalf("have %d want %d err %v", have, want, err)
	}
}

func TestSetPINChecked_AnotherPINSetMeanwhileIsNotOverwritten(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	a, _ := s.CreateUser(ctx, User{Name: "Anna", Role: RoleUser, PinHash: "p1"})
	saw := ProfileState{Name: "Anna", Role: RoleUser, PinHash: "p1", Created: a.CreatedAt, Profiles: 1}
	s.SetPIN(ctx, a.ID, "p2", ChangeEntry{Action: "x", Summary: "x"}) // someone sets another PIN
	if err := s.SetPINChecked(ctx, a.ID, saw, "", ChangeEntry{Action: "x", Summary: "x"}); !errors.Is(err, ErrChanged) {
		t.Fatalf("%v", err)
	}
}

func TestSetPINChecked_ARecreatedProfileWithTheSameNumberNameRoleAndPINIsAnother(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	a, _ := s.CreateUser(ctx, User{Name: "Anna", Role: RoleUser, PinHash: "p"})
	saw := ProfileState{Name: "Anna", Role: RoleUser, PinHash: "p", Created: a.CreatedAt, Profiles: 1}
	s.DeleteUser(ctx, a.ID)
	time.Sleep(1100 * time.Millisecond) // the creation time has a resolution of a second
	b, _ := s.CreateUser(ctx, User{Name: "Anna", Role: RoleUser, PinHash: "p"})
	if b.ID != a.ID {
		t.Skip("the number was not reused here")
	}
	if err := s.SetPINChecked(ctx, b.ID, saw, "", ChangeEntry{Action: "x", Summary: "x"}); !errors.Is(err, ErrChanged) {
		t.Fatalf("%v", err)
	}
}

func TestResetAuthChecked_ASignInSetMeanwhileIsNotDeleted(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	w := func(k, v string) {
		s.WriteSettings(ctx, []SettingWrite{{UserID: 0, Key: k, Value: []byte(v)}}, ChangeEntry{})
	}
	w("auth.enabled", "true")
	w("auth.username", `"old"`)
	saw := map[string]string{"auth.enabled": "true", "auth.username": `"old"`}
	w("auth.username", `"new"`) // changed after the look
	if err := s.ResetAuthChecked(ctx, saw, ChangeEntry{Action: "a", Summary: "b"}); !errors.Is(err, ErrChanged) {
		t.Fatalf("%v", err)
	}
	if got, _ := s.Settings(ctx, 0); got["auth.username"] == nil {
		t.Fatal("the new sign-in was deleted")
	}
	saw["auth.username"] = `"new"`
	if err := s.ResetAuthChecked(ctx, saw, ChangeEntry{Action: "a", Summary: "b"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Settings(ctx, 0); got["auth.username"] != nil || got["auth.enabled"] != nil {
		t.Fatal("not removed")
	}
}
