package hubs

import (
	"net"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSearchTarget(t *testing.T) {
	msearch := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nst: upnp:rootdevice\r\n\r\n"
	if got := searchTarget([]byte(msearch)); got != "upnp:rootdevice" {
		t.Errorf("ST = %q", got)
	}
	for _, b := range []string{"NOTIFY * HTTP/1.1\r\nST: ssdp:all\r\n\r\n", "GET / HTTP/1.1\r\n\r\n", "", "M-SEARCH * HTTP/1.1\r\n\r\n"} {
		if got := searchTarget([]byte(b)); got != "" {
			t.Errorf("%q gave %q", b, got)
		}
	}
}

func TestTunerUDN_StablePerFeedAndHidesTheKey(t *testing.T) {
	a, b := tunerUDN("key-one-0123456789"), tunerUDN("key-two-0123456789")
	if a == b || a != tunerUDN("key-one-0123456789") {
		t.Fatalf("not stable per feed: %s %s", a, b)
	}
	if len(a) != 36 || strings.Contains(a, "key") {
		t.Errorf("not a uuid: %s", a)
	}
}

// The responder answers a search on a unicast socket the way it would on the
// multicast group: it names the description, the target it was asked for, and
// the device; and it stays quiet for other targets and when no feed holds the port.
func TestServeSSDP_AnswersSearchesForTheTuner(t *testing.T) {
	server, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback UDP:", err)
	}
	defer server.Close()
	udn := tunerUDN("some-feed-key-01234567")
	var holding atomic.Bool // read by the responder's goroutine
	holding.Store(true)
	go serveSSDP(server, func() string {
		if holding.Load() {
			return udn
		}
		return ""
	}, func(net.Addr) string { return "http://192.168.1.50:8767/device.xml" }, nil)

	client, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ask := func(st string) string {
		t.Helper()
		msg := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: " + st + "\r\n\r\n"
		if _, err := client.WriteTo([]byte(msg), server.LocalAddr()); err != nil {
			t.Fatal(err)
		}
		_ = client.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		buf := make([]byte, 2048)
		n, _, err := client.ReadFrom(buf)
		if err != nil {
			return ""
		}
		return string(buf[:n])
	}

	for _, st := range []string{"ssdp:all", "upnp:rootdevice", ssdpDeviceType, "uuid:" + udn} {
		got := ask(st)
		if !strings.HasPrefix(got, "HTTP/1.1 200 OK") || !strings.Contains(got, "LOCATION: http://192.168.1.50:8767/device.xml") || !strings.Contains(got, "USN: uuid:"+udn) {
			t.Errorf("answer to %s: %q", st, got)
		}
	}
	if got := ask("ssdp:all"); !strings.Contains(got, "ST: upnp:rootdevice") {
		t.Errorf("ssdp:all is answered as the root device: %q", got)
	}
	if got := ask("urn:schemas-upnp-org:device:MediaRenderer:1"); got != "" {
		t.Errorf("another device type was answered: %q", got)
	}
	holding.Store(false)
	if got := ask("ssdp:all"); got != "" {
		t.Errorf("no feed holds the port, yet: %q", got)
	}
}

func TestWriteDeviceXML(t *testing.T) {
	rec := httptest.NewRecorder()
	writeDeviceXML(rec, "Plex", "feed-key-0123456789ab", "http://192.168.1.50:8767")
	body := rec.Body.String()
	for _, want := range []string{"<friendlyName>Plex</friendlyName>", "<URLBase>http://192.168.1.50:8767</URLBase>", ssdpDeviceType, "<UDN>uuid:" + tunerUDN("feed-key-0123456789ab") + "</UDN>", "HDTC-2US"} {
		if !strings.Contains(body, want) {
			t.Errorf("device.xml lacks %s:\n%s", want, body)
		}
	}
	if strings.Contains(body, "feed-key-0123456789ab") {
		t.Error("device.xml holds the key")
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/xml") {
		t.Errorf("content type %q", ct)
	}
}
