package hubs

import "testing"

func TestRateGroupIsTheSeriesFolderWithoutItsSeasonFolder(t *testing.T) {
	for in, want := range map[string]string{
		"/media/hdd/movie/serien/Dark/Season 1/":  "/media/hdd/movie/serien/Dark/",
		"/media/hdd/movie/serien/Dark/Staffel 12": "/media/hdd/movie/serien/Dark/",
		"/media/hdd/movie/serien/Dark/":           "/media/hdd/movie/serien/Dark/",
		"/media/hdd/movie/":                       "/media/hdd/movie/",
	} {
		if got := rateGroup(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestMedianOfTheDataRates(t *testing.T) {
	if median(nil) != 0 || median([]float64{5}) != 5 || median([]float64{9, 1, 5}) != 5 {
		t.Error("median")
	}
}
