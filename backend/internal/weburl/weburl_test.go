package weburl

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	ok := map[string]string{
		"https://box.example.org":                  "https://box.example.org",
		"  HTTPS://Box.example.org/dh?a=b#c  ":     "https://Box.example.org/dh?a=b#c",
		"http://192.0.2.43:8765":                 "http://192.0.2.43:8765",
		"http://box.local:8765":                    "http://box.local:8765",
		"http://my-nas":                            "http://my-nas",
		"http://host1.example.org":                 "http://host1.example.org",
		"http://10.0.0.1.example.org":              "http://10.0.0.1.example.org",
		"http://192.168.1.10":                      "http://192.168.1.10",
		"http://[::ffff:192.168.1.10]:80":          "http://[::ffff:192.168.1.10]:80",
		"http://[fd00::1]:8765/x":                  "http://[fd00::1]:8765/x",
		"https://proxy.example.org/sub/path?q=1#f": "https://proxy.example.org/sub/path?q=1#f",
	}
	for in, want := range ok {
		got, err := Parse(in)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := map[string]error{
		"":                          ErrScheme,
		"box.example.org":           ErrScheme,
		"ftp://box.example.org":     ErrScheme,
		"https://":                  ErrHost,
		"http://:8765":              ErrHost,
		"http://box:0":              ErrPort,
		"http://box:70000":          ErrPort,
		"http://box:":               ErrPort,
		"http://localhost:8765":     ErrLocal,
		"http://LOCALHOST":          ErrLocal,
		"http://a.localhost":        ErrLocal,
		"http://127.0.0.1":          ErrLocal,
		"http://127.1.2.3:80":       ErrLocal,
		"http://[::1]:8765":         ErrLocal,
		"http://0.0.0.0":            ErrLocal,
		"http://[::]":               ErrLocal,
		"http://127.1:8765":         ErrNumeric,
		"http://192.168.1.999:8765": ErrNumeric,
		"http://2130706433":         ErrNumeric,
		"http://0x7f.1":             ErrNumeric,
		"http://0x7f000001":         ErrNumeric,
		"http://192.168.1":          ErrNumeric,
		"http://192.168.001.010":    ErrNumeric,
		"http://1.2.3.4.5":          ErrNumeric,
		"http://[::ffff:127.0.0.1]": ErrLocal,
		"https://u:p@box.example":   ErrUserinfo,
		"https://" + strings.Repeat("a", 200) + ".org": ErrLength,
	}
	for in, want := range bad {
		if _, err := Parse(in); err != want {
			t.Errorf("Parse(%q) error = %v; want %v", in, err, want)
		}
	}
	// the length is bytes: 70 three-byte characters are 210 bytes
	if _, err := Parse("https://" + strings.Repeat("€", 70) + ".org"); err != ErrLength {
		t.Errorf("multibyte length: %v", err)
	}
}
