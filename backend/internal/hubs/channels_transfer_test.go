package hubs

import (
	"strings"
	"testing"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

func TestMaskAddress(t *testing.T) {
	for _, c := range []struct {
		in, want string
		changed  bool
	}{
		{"http://user:secret@cam.example:8080/live.m3u8", "http://USER:PASS@cam.example:8080/live.m3u8", true},
		{"http://tv.example/get.php?username=me&password=hunter2&type=m3u", "http://tv.example/get.php?username=USER&password=PASS&type=m3u", true},
		{"http://tv.example/live/me/hunter2/1234.ts", "http://tv.example/live/USER/PASS/1234.ts", true},
		{"http://tv.example/movie/me/hunter2/55.mkv?token=abc#frag", "http://tv.example/movie/USER/PASS/55.mkv?token=PASS#frag", true},
		{"http://news.example/live.m3u8", "http://news.example/live.m3u8", false},
		{"http://news.example/live.m3u8?quality=hd", "http://news.example/live.m3u8?quality=hd", false},
		{"http://USER:PASS@cam.example/x", "http://USER:PASS@cam.example/x", false}, // already masked
		{"rtsp://admin@192.168.1.9/stream", "rtsp://USER@192.168.1.9/stream", true},
		{"not an address", "not an address", false},
	} {
		got, changed := maskAddress(c.in)
		if got != c.want || changed != c.changed {
			t.Errorf("maskAddress(%q) = %q, %v; want %q, %v", c.in, got, changed, c.want, c.changed)
		}
	}
}

func TestMaskRefKeepsTheNameAndTheIdentity(t *testing.T) {
	ref := `4097:0:19:283D:3FB:1:C00000:0:0:0:http%3a//user%3asecret@cam.example/live.m3u8:Cam`
	got, changed := maskRef(ref)
	want := `4097:0:19:283D:3FB:1:C00000:0:0:0:http%3a//USER%3aPASS@cam.example/live.m3u8:Cam`
	if !changed || got != want {
		t.Fatalf("got %q (%v), want %q", got, changed, want)
	}
	if again, changed := maskRef(got); changed || again != got {
		t.Fatalf("masking twice: %q (%v)", again, changed)
	}
}

func TestLoginPlaceholder(t *testing.T) {
	for in, want := range map[string]bool{
		"http://USER:PASS@cam.example/x":                        true,
		"http://tv.example/get.php?username=USER&password=PASS": true,
		"http://tv.example/live/USER/PASS/1.ts":                 true,
		"http://tv.example/get.php?user=anna":                   false,
		"http://news.example/live.m3u8":                         false,
	} {
		if got := loginPlaceholder(in); got != want {
			t.Errorf("loginPlaceholder(%q) = %v", in, got)
		}
	}
}

func TestDetectFormat(t *testing.T) {
	for in, want := range map[string]string{
		"#NAME Free TV\n#SERVICE 1:0:19:283D:3FB:1:C00000:0:0:0:\n": "bouquet",
		"\ufeff#EXTM3U\n#EXTINF:-1,A\nhttp://a.example/x\n":         "m3u",
		"name;address\nA;http://a.example/x\n":                      "csv",
		"position,kind,name,type\n1,stream,A,4097\n":                "csv",
		"just some text": "",
		"":               "",
	} {
		if got := detectFormat([]byte(in)); got != want {
			t.Errorf("detectFormat(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReadBouquetFile(t *testing.T) {
	name, entries, skipped := readBouquetFile("#NAME Mine\r\n" +
		"#SERVICE 1:64:1:0:0:0:0:0:0:0::News\n#DESCRIPTION News\n" +
		"#SERVICE 1:0:19:2B66:3F3:1:C00000:0:0:0:\n#DESCRIPTION ZDF HD\n" +
		"#SERVICE 4097:0:1:0:0:0:0:0:0:0:http%3a//a.example/x:Alpha\n#DESCRIPTION Alpha\n" +
		"#SERVICE 1:7:1:0:0:0:0:0:0:0:FROM BOUQUET \"userbouquet.x.tv\" ORDER BY bouquet\n")
	if name != "Mine" || len(entries) != 3 || len(skipped) != 1 || skipped[0].Reason != "nested" {
		t.Fatalf("name %q entries %+v skipped %+v", name, entries, skipped)
	}
	if !entries[0].Marker || entries[0].Name != "News" {
		t.Errorf("heading: %+v", entries[0])
	}
	if entries[1].Name != "ZDF HD" || entries[1].Ref != "1:0:19:2B66:3F3:1:C00000:0:0:0:" || entries[1].URL != "" {
		t.Errorf("tuner channel: %+v", entries[1])
	}
	if entries[2].Name != "Alpha" || entries[2].URL != "http://a.example/x" {
		t.Errorf("stream: %+v", entries[2])
	}
}

func TestReadCSVAcceptsAnAddressOrAReference(t *testing.T) {
	entries, skipped, err := readCSV([]byte("name;address;type;group\nAlpha;http://a.example/x;1;News\n;;;\nBeta;rtsp://b.example/y;;\n"))
	if err != nil || len(entries) != 2 || len(skipped) != 1 {
		t.Fatalf("%+v %+v %v", entries, skipped, err)
	}
	if !strings.HasPrefix(entries[0].Ref, "1:0:1:") || entries[0].URL != "http://a.example/x" || entries[0].Group != "News" {
		t.Errorf("type 1: %+v", entries[0])
	}
	if !strings.HasPrefix(entries[1].Ref, "4097:") {
		t.Errorf("default type: %+v", entries[1])
	}
	if _, _, err := readCSV([]byte("a,b\n1,2\n")); err == nil {
		t.Error("a table without a name column is not ours")
	}
}

func TestFindDuplicatesByReferenceAddressAndName(t *testing.T) {
	svc := func(ref, name string) webcontrol.Service {
		return webcontrol.Service{ServiceReference: ref, ServiceName: name}
	}
	list := []webcontrol.Service{
		svc("1:0:19:2B66:3F3:1:C00000:0:0:0:", "ZDF HD"),
		svc("1:0:19:2B66:3F3:1:C00000:0:0:0:", "ZDF HD"), // the same reference again
		svc("4097:0:1:0:0:0:0:0:0:0:http%3a//a.example/x:Alpha", "Alpha"),
		svc("1:0:1:0:0:0:0:0:0:0:http%3a//a.example/x:Alpha 2", "Alpha 2"), // the same address, another type
		svc("4097:0:1:0:0:0:0:0:0:0:http%3a//b.example/y:Beta", "Beta"),
		svc("4097:0:1:0:0:0:0:0:0:0:http%3a//c.example/z:Beta HD", "Beta HD"), // the same name apart from the quality
		svc("1:64:1:0:0:0:0:0:0:0::Heading", "Heading"),
		svc("4097:0:1:0:0:0:0:0:0:0:http%3a//d.example/q:Solo", "Solo"),
	}
	got := findDuplicates(BouquetSummary{Ref: "b", Name: "B"}, list)
	if len(got) != 3 {
		t.Fatalf("groups: %+v", got)
	}
	for i, reason := range []string{"reference", "address", "name"} {
		if got[i].Reason != reason || len(got[i].Entries) != 2 || !got[i].Entries[0].Keep || got[i].Entries[1].Keep {
			t.Errorf("group %d: %+v", i, got[i])
		}
	}
	if got[0].Entries[1].Position != 2 || got[2].Entries[1].Position != 6 {
		t.Errorf("positions count channels, not headings: %+v / %+v", got[0], got[2])
	}
}
