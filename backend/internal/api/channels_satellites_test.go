package api_test

import (
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol/mock"
)

type satelliteAll struct {
	Channels []struct {
		Name      string `json:"name"`
		Satellite string `json:"satellite"`
	} `json:"channels"`
	Satellites []struct {
		Key   string `json:"key"`
		Name  string `json:"name"`
		Count int    `json:"count"`
	} `json:"satellites"`
}

// Where a channel comes from is read out of its reference; the name comes from
// satellites.xml, the count per place is what the filter shows.
func TestChannels_AllServicesCarryTheirSatellite(t *testing.T) {
	e := newEnvWith(t, mock.New())
	var all satelliteAll
	e.json(t, "GET", "/api/v1/channels/all", "", nil, 200, &all)
	for _, c := range all.Channels {
		if c.Name == "Das Erste HD" && c.Satellite != "192" {
			t.Fatalf("Das Erste HD sits on %q, want 192", c.Satellite)
		}
	}
	if len(all.Satellites) == 0 || all.Satellites[0].Key != "192" || all.Satellites[0].Count == 0 {
		t.Fatalf("satellites: %+v", all.Satellites)
	}
	if got := all.Satellites[0].Name; got != "Astra 1KR/1L/1M/1N (19.2E)" {
		t.Fatalf("name from satellites.xml: %q", got)
	}
}

// A box that serves no files still lists the places, only without names.
func TestChannels_SatelliteNamesAreOptional(t *testing.T) {
	m := mock.New()
	m.NoBoxFiles = true
	e := newEnvWith(t, m)
	var all satelliteAll
	e.json(t, "GET", "/api/v1/channels/all", "", nil, 200, &all)
	if len(all.Satellites) == 0 || all.Satellites[0].Name != "" {
		t.Fatalf("satellites without a file: %+v", all.Satellites)
	}
}
