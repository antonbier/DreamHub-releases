package hubs

import (
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/boxes"
	"github.com/antonbier/DreamHub/backend/internal/store"
	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

func TestTunerHint(t *testing.T) {
	free := webcontrol.TunerState{Name: "A"}
	live := webcontrol.TunerState{Name: "B", Live: "19.2° O / ZDF HD"}
	rec := webcontrol.TunerState{Name: "A", Rec: "19.2° O / Das Erste HD"}
	cases := []struct {
		name         string
		in           []webcontrol.TunerState
		hint         string
		tuners, busy int
		recs         int
	}{
		{"nothing said", nil, TVHintUnknown, 0, 0, 0},
		{"one idle tuner", []webcontrol.TunerState{free}, TVHintFree, 1, 0, 0},
		{"one tuner shows live", []webcontrol.TunerState{live}, TVHintWatching, 1, 1, 0},
		{"one tuner records", []webcontrol.TunerState{rec}, TVHintRecording, 1, 1, 1},
		{"two: one records, one free", []webcontrol.TunerState{rec, free}, TVHintFree, 2, 1, 1},
		{"two: record and live", []webcontrol.TunerState{rec, live}, TVHintRecording, 2, 2, 1},
	}
	for _, c := range cases {
		hint, n, b, r := tvTunerHint(c.in)
		if hint != c.hint || n != c.tuners || b != c.busy || len(r) != c.recs || r == nil {
			t.Errorf("%s: %s %d %d %v", c.name, hint, n, b, r)
		}
	}
}

func TestTunerOn(t *testing.T) {
	st := []webcontrol.TunerState{{Live: "19.2° O / ZDF HD"}, {Rec: "19.2° O / Das Erste HD"}}
	for name, want := range map[string]string{"ZDF HD": "live", "Das Erste HD": "rec", "ARD": "", "": ""} {
		if got := tvTunerOn(st, name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
	if tvTunerOn([]webcontrol.TunerState{{Live: "ZDF HD"}}, "ZDF HD") != "live" {
		t.Error("a name without a satellite prefix is still the channel")
	}
}

func TestParseLength(t *testing.T) {
	for in, want := range map[string]int64{"43:20": 2600, "1:02:03": 3723, "": 0, "x:1": 0, "5": 0, "1:2:3:4": 0, "-1:00": 0} {
		if got := parseLength(in); got != want {
			t.Errorf("%q: %d, want %d", in, got, want)
		}
	}
}

func TestBoxURLsCarryNoLogin(t *testing.T) {
	e := boxes.Entry{Box: store.Box{URL: "http://root:pw@[fe80::1]:81"}}
	if u := tvStreamURL(e, "1:0:1:"); u != "http://[fe80::1]:8001/1:0:1:" {
		t.Errorf("stream: %s", u)
	}
	if u := tvFileURL(e, "/media/hdd/movie/a b.ts"); u != "http://[fe80::1]:81/file?file=%2Fmedia%2Fhdd%2Fmovie%2Fa+b.ts" {
		t.Errorf("file: %s", u)
	}
	if tvStreamURL(boxes.Entry{}, "x") != "" || tvFileURL(boxes.Entry{}, "/x") != "" {
		t.Error("a box without an address has no URLs")
	}
}
