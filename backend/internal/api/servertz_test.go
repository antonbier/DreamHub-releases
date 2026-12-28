package api

import "testing"

// In the container TZ names the zone while /etc/localtime points at Etc/UTC: TZ wins, as it does for Go's time.Local.
func TestServerTimeZoneHonoursTZFirst(t *testing.T) {
	link := func() (string, error) { return "/usr/share/zoneinfo/Etc/UTC", nil }
	for _, c := range []struct{ tz, want string }{
		{"Europe/Berlin", "Europe/Berlin"},
		{":Europe/Berlin", "Europe/Berlin"},
		{"UTC", "UTC"}, // an IANA name without a slash
		{"Local", "Etc/UTC"},
		{"", "Etc/UTC"},
		{"Not/AZone", "Etc/UTC"},
		{"CET-1", "Etc/UTC"}, // a POSIX rule is no IANA name
	} {
		if got := serverTimeZoneFrom(c.tz, link); got != c.want {
			t.Errorf("TZ=%q: got %q, want %q", c.tz, got, c.want)
		}
	}
}
