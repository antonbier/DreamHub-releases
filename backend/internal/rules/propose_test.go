package rules

import (
	"errors"
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

func TestPrepareProposal(t *testing.T) {
	cat := catalog(t)
	all := func(string) bool { return true }

	r, canon, err := PrepareProposal(cat, []byte(good), admin(), all)
	if err != nil || len(canon) == 0 {
		t.Fatalf("good rule: %v", err)
	}
	if got := strings.Join(r.Uses(), ","); got != "disk.free,adscan.run" {
		t.Errorf("Uses = %q", got)
	}

	// Run is never proposed.
	run := strings.Replace(good, `"stage": "propose"`, `"stage": "run"`, 1)
	if _, _, err := PrepareProposal(cat, []byte(run), admin(), all); err == nil || !strings.Contains(err.Error(), "$.stage") {
		t.Errorf("run stage: %v", err)
	}

	// The token's allow-list binds the rule, each capability named once.
	only := func(id string) bool { return id == "disk.free" }
	_, _, err = PrepareProposal(cat, []byte(good), admin(), only)
	var ve *ValidationError
	if !errors.As(err, &ve) || len(ve.Issues) != 1 || !strings.Contains(ve.Issues[0].Message, "adscan.run") {
		t.Errorf("allow-list: %v", err)
	}

	// The owner needs automation.manage.
	viewer := perm.For(store.User{Role: store.RoleUser})
	if _, _, err := PrepareProposal(cat, []byte(good), viewer, all); !errors.Is(err, ErrForbidden) {
		t.Errorf("viewer: %v", err)
	}
}
