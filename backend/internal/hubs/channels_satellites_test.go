package hubs

import "testing"

func TestSatelliteKey(t *testing.T) {
	for ref, want := range map[string]string{
		"1:0:19:283D:3FB:1:C00000:0:0:0:":    "192",
		"1:0:1:1:1:1:FFFF0000:0:0:0:":        "C",
		"1:0:1:1:1:1:EEEE0000:0:0:0:":        "T",
		"1:0:1:1:1:1:13E0000:0:0:0:":         "318", // 31.8° E, not west
		"1:0:1:1:1:1:E080000:0:0:0:":         "-8",  // 0.8° W: 3592
		"1:0:1:1:1:1:0:0:0:0:":               "",
		"4097:0:1:0:0:0:0:0:0:0:http%3a//x:": "",
		"1:64:0:0:0:0:0:0:0:0:":              "",
	} {
		if got := satelliteKey(ref); got != want {
			t.Errorf("%s: got %q want %q", ref, got, want)
		}
	}
}

func TestParseSatellites(t *testing.T) {
	got := parseSatellites([]byte(`<satellites><sat name="Thor (0.8W)" position="-8"/><satellite name="Astra" position="192"><transponder frequency="1"/></satellite><sat position="5"/></satellites>`))
	if got["-8"] != "Thor (0.8W)" || got["192"] != "Astra" || len(got) != 2 {
		t.Fatalf("%v", got)
	}
}
