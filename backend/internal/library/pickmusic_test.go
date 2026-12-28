package library

import (
	"reflect"
	"testing"
)

func TestPickMusic(t *testing.T) {
	ids := []string{"a", "b", "c"}
	if got := PickMusic(ids, nil); !reflect.DeepEqual(got, ids) {
		t.Errorf("no choice reads every library: %v", got)
	}
	if got := PickMusic(ids, map[string]bool{"x": true}); !reflect.DeepEqual(got, ids) {
		t.Errorf("a choice that names no music library reads every one: %v", got)
	}
	if got := PickMusic(ids, map[string]bool{"b": true, "x": true}); !reflect.DeepEqual(got, []string{"b"}) {
		t.Errorf("a chosen library alone: %v", got)
	}
}
