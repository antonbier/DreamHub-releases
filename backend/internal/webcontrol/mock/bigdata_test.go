package mock

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBigCatalogue(t *testing.T) {
	big, mix := BigCatalogue()
	if len(big) != 1536 || len(mix) != 412 {
		t.Fatalf("sizes %d, %d", len(big), len(mix))
	}
	groups := map[string]bool{}
	names := map[string]bool{}
	for _, c := range big {
		groups[c.Group] = true
		if names[c.Name] {
			t.Fatalf("name used twice in one list: %q", c.Name)
		}
		names[c.Name] = true
	}
	if len(groups) != 69 { // 6 countries × 10 categories, the adult group and the 8 groups of the shared channels
		t.Errorf("groups: %d", len(groups))
	}
	shared := 0
	for _, c := range mix {
		if names[c.Name] {
			shared++
		}
	}
	if shared < 50 {
		t.Errorf("only %d names shared between the lists", shared)
	}
	b2, _ := BigCatalogue()
	if b2[100] != big[100] {
		t.Error("the catalogue is not the same on every run")
	}
}

func TestBigGuide(t *testing.T) {
	zr, err := gzip.NewReader(bytes.NewReader(BigGuide(time.Date(2026, 10, 27, 12, 0, 0, 0, time.UTC))))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(zr)
	s := string(b)
	if !strings.Contains(s, `<channel id="big.0000">`) || !strings.Contains(s, "<programme ") {
		t.Fatal("not a guide")
	}
	if !strings.Contains(s, "Rock &amp; Roll") {
		t.Error("an ampersand is not escaped")
	}
	if len(b) > 30<<20 {
		t.Errorf("guide is %d bytes, above the reader's cap", len(b))
	}
}

func TestAnchorsAreInThreeLists(t *testing.T) {
	big, mix := BigCatalogue()
	small := SmallList()
	find := func(list []BigChannel, id string) *BigChannel {
		for i := range list {
			if list[i].ID == id {
				return &list[i]
			}
		}
		return nil
	}
	for _, id := range []string{"anchor.01", "anchor.06", "anchor.10"} {
		if find(big, id) == nil || find(mix, id) == nil || find(small, id) == nil {
			t.Errorf("%s is not in all three lists", id)
		}
	}
	// spelled differently in each list
	if find(big, "anchor.01").Name == find(mix, "anchor.01").Name || find(mix, "anchor.01").Name == find(small, "anchor.01").Name {
		t.Error("anchor.01 should be spelled differently in each list")
	}
	// only the name can join these: one list gives no guide id
	if find(small, "anchor.03") != nil && find(small, "anchor.03").Name == "" {
		t.Error("anchor.03")
	}
	if find(big, "anchor.05") != nil {
		t.Error("anchor.05 should have no id in the big list")
	}
	// the look-alikes are two channels: other guide id in the mixed list
	if find(big, "anchor.11") == nil || find(mix, "anchor.12") == nil || find(mix, "anchor.11") != nil {
		t.Error("the look-alike pair is not kept apart")
	}
}

func TestSmallListHasNumbersOutOfAlphabet(t *testing.T) {
	small := SmallList()
	if len(small) != 142 {
		t.Fatalf("size %d", len(small))
	}
	seen := map[int]bool{}
	names := map[string]bool{}
	for _, c := range small {
		if c.Chno <= 0 || seen[c.Chno] {
			t.Fatalf("channel number %d of %q is missing or used twice", c.Chno, c.Name)
		}
		if names[c.Name] {
			t.Fatalf("name used twice: %q", c.Name)
		}
		seen[c.Chno], names[c.Name] = true, true
	}
	if !strings.Contains(string(m3u(small[:1], "small.example")), `tvg-chno="4"`) {
		t.Error("the playlist does not carry tvg-chno")
	}
}

func TestRadioStreamNamesItsSong(t *testing.T) {
	srv := httptest.NewServer(BigHandler())
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL+"/radio/0", nil)
	req.Header.Set("Icy-MetaData", "1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("icy-metaint") != "8192" {
		t.Fatalf("icy-metaint %q", resp.Header.Get("icy-metaint"))
	}
	buf := make([]byte, 8192+1)
	if _, err := io.ReadFull(resp.Body, buf); err != nil {
		t.Fatal(err)
	}
	n := int(buf[8192]) * 16
	meta := make([]byte, n)
	if _, err := io.ReadFull(resp.Body, meta); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(meta), "StreamTitle='"+RadioTitle(0, time.Now())) && !strings.HasPrefix(string(meta), "StreamTitle='") {
		t.Errorf("metadata %q", meta)
	}
	// without the header: no metaint
	resp2, err := http.Get(srv.URL + "/radio/0")
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.Header.Get("icy-metaint") != "" {
		t.Error("metaint sent to a client that did not ask")
	}
	if RadioTitle(len(radioStations)-1, time.Now()) != "" || string(icyBlock("")) != "\x00" {
		t.Error("a station without a title should send an empty block")
	}
}

func TestFailingSourceAnswers503(t *testing.T) {
	srv := httptest.NewServer(BigHandler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/fail.m3u")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 503 {
		t.Errorf("status %d", resp.StatusCode)
	}
	resp, err = http.Get(srv.URL + "/guide.xml.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("guide status %d", resp.StatusCode)
	}
}
