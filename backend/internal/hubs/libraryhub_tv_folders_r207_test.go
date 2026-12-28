package hubs

import (
	"net/url"
	"strings"
	"testing"
)

// R2-07: a continuation or a path that no chosen location holds is refused, not answered with the location list.
func TestTVFoldersContinuationWithoutLocationIsRefused(t *testing.T) {
	f := newFolderFixture(t)
	loc := tvFolderRootID(fixRoot)
	_, p, _ := f.call(t, url.Values{"loc": {loc}, "n": {"1"}}.Encode())
	if p.Next == "" {
		t.Fatal("fixture has no second page")
	}
	if code, _, body := f.call(t, url.Values{"after": {p.Next}}.Encode()); code != 400 || !strings.Contains(body, "invalid_cursor") {
		t.Errorf("after without loc: %d %.100s", code, body)
	}
	if code, _, _ := f.call(t, url.Values{"path": {"Big"}}.Encode()); code != 400 {
		t.Errorf("path without loc: %d", code)
	}
	if code, _, _ := f.call(t, ""); code != 200 {
		t.Errorf("the plain top request still answers the locations: %d", code)
	}
}
