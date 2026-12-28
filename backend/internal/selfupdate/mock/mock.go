// Package mock is an in-memory selfupdate.Updater: one newer release on
// GitHub, and an install that "finishes" at once without changing anything,
// so the About card's flow can be clicked through against the mock box.
package mock

import (
	"context"
	"sync"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/selfupdate"
)

// Updater is the in-memory Updater.
type Updater struct {
	// Release is what Latest offers when it is newer than the running
	// version (default 99.0.0 from GitHub); Err makes Latest fail.
	Release *selfupdate.Release
	Err     error
	// StartErr makes Start fail.
	StartErr error
	// Started records every Start (tests).
	Started []selfupdate.Release

	mu  sync.Mutex
	run *selfupdate.Run
}

var _ selfupdate.Updater = (*Updater)(nil)

func (u *Updater) Latest(_ context.Context, current string) (*selfupdate.Release, error) {
	if u.Err != nil {
		return nil, u.Err
	}
	rel := u.Release
	if rel == nil {
		rel = &selfupdate.Release{Version: "99.0.0", Source: selfupdate.SourceGitHub, Package: "dreamhub",
			Page: "https://github.com/" + selfupdate.Repo + "/releases"}
	}
	if !selfupdate.Newer(rel.Version, current) {
		return nil, nil
	}
	r := *rel
	return &r, nil
}

func (u *Updater) Start(_ context.Context, current string, rel selfupdate.Release) error {
	if u.StartErr != nil {
		return u.StartErr
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.Started = append(u.Started, rel)
	u.run = &selfupdate.Run{From: current, To: rel.Version, Source: rel.Source, StartedAt: time.Now().UTC(),
		Finished: true, OK: true, Output: "mock: nothing was installed"}
	return nil
}

func (u *Updater) LastRun(context.Context) (*selfupdate.Run, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.run == nil {
		return nil, nil
	}
	r := *u.run
	return &r, nil
}
