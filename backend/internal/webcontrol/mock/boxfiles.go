package mock

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/antonbier/DreamHub/backend/internal/webcontrol"
)

// The mock box's files (webcontrol.BoxFileReader): Netcast's source files in
// the layout of a Dreambox One with the Gemini plugins (ARCHITECTURE.md,
// "Netcast sources on the One"), with made-up addresses.
var (
	_ webcontrol.BoxFileReader = (*Client)(nil)
	_ webcontrol.BoxFileWriter = (*Client)(nil)
)

// gzipped compresses what Netcast stores gzipped (Samsung TV Plus's list).
func gzipped(s string) []byte {
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	zw.Write([]byte(s))
	zw.Close()
	return b.Bytes()
}

// MockParentalPIN is the PIN of the mock box's parental control. Made up; a
// real box's PIN is never stored or shown by DreamHub.
const MockParentalPIN = "1234"

// Files of the box's channel list: the services (a sample of lamedb, the
// third line of each service says what the channel needs: a "C:" entry is a
// conditional access system, so the channel is encrypted), the blacklist of
// locked channels and a settings file that says whether parental control is
// set up. Only the lines DreamHub reads.
const (
	lamedbPath     = "/etc/enigma2/lamedb"
	blacklistPath  = "/etc/enigma2/blacklist"
	settingsPath   = "/etc/enigma2/settings"
	satellitesPath = "/etc/tuxbox/satellites.xml"
)

// A small satellites.xml: the real one has 225 satellites; the names are as
// the reference box has them (west positions are negative).
const mockSatellites = `<?xml version="1.0" encoding="UTF-8"?>
<satellites>
	<sat name="Hotbird 13.0E" flags="1" position="130"/>
	<sat name="Astra 1KR/1L/1M/1N (19.2E)" flags="1" position="192">
		<transponder frequency="12663000" symbol_rate="22000000" polarization="0"/>
	</sat>
	<sat name="Thor 5/6/7 (0.8W)" flags="1" position="-8"/>
</satellites>
`

const mockLamedb = `eDVB services /4/
transponders
00c00000:03f3:0001
	s 12663000:22000000:0:3:192:2:0:0
/
00c00000:03fb:0001
	s 11494000:22000000:0:3:192:2:0:0
/
00c00000:0441:0001
	s 12188000:27500000:0:3:192:2:0:0
/
end
services
283d:00c00000:03fb:0001:25:0
Das Erste HD
p:ARD,c:00283d
283e:00c00000:03fb:0001:25:0
arte HD
p:ARD,c:00283e
2b66:00c00000:03f3:0001:25:0
ZDF HD
p:ZDFvision,c:002b66
2b7a:00c00000:03f3:0001:25:0
zdf_neo HD
p:ZDFvision,c:002b7a
2ee3:00c00000:0441:0001:25:0
RTL Television
p:RTL Group,c:002ee3,C:1702,C:0b00,f:4
2f1c:00c00000:0441:0001:1:0
kabel eins
p:ProSiebenSat.1,c:002f1c
end
`

func mockBoxFiles() map[string][]byte {
	return map[string][]byte{
		lamedbPath:     []byte(mockLamedb),
		satellitesPath: []byte(mockSatellites),
		blacklistPath:  []byte("1:0:1:2F1C:441:1:C00000:0:0:0:\n"),
		settingsPath:   []byte("config.ParentalControl.configured=true\nconfig.ParentalControl.type=blacklist\n"),
		"/data/Netcast/server/netcastserver_samsungtvplusapi": gzipped(`{"slug":"stvp-{id}","headers":{},"regions":{
			"de":{"name":"Germany","logo":"https://flags.example/de.png","channels":{
				"DE100":{"name":"Euronews LIVE","chno":4601,"group":"News","logo":"https://logos.example/euronews.png","programs":[]},
				"DE200":{"name":"100% Kino: Film","chno":4602,"group":"Filme"},
				"DE300":{"name":"Sony One | Action","chno":4603,"group":"Filme"}}},
			"at":{"name":"Austria","channels":{"AT100":{"name":"Servus","chno":10,"group":"News"}}}}}`),
		"/data/Netcast/server/epgChannelList_netcastserver_plutotvapi.json": []byte(`{"name":"PlutoTV","entrys":[
			{"id":"66c45b1803e3b20008d8c200","name":"CNNi","active":1},{"id":"abc123","name":"Euronews","active":1}]}`),
		"/etc/enigma2/netcastserver_gemini.json": []byte(`{"serverlist":[
			{"id":"kodi","name":"Kodi IPTV","mainUrl":"https://iptv.example/kodi/playlist.m3u","mediatype":"playlist_live","desc":"Live"},
			{"id":"lgat","name":"LG Channels AT","mainUrl":"https://iptv.example/lg/at.m3u8","mediatype":"playlist_live"}]}`),
		"/etc/enigma2/netcastserver_plutotv.json": []byte(`{"serverlist":[
			{"id":"pluto","name":"Pluto TV","mediatype":"api","epgUpdate":"3600","Username":"me","Password":"hunter2"}]}`),
		"/etc/enigma2/netcastepg_gemini.json": []byte(`{"entrys":[
			{"id":"gemini","name":"XMLTV DE","url":"https://epg.example/de.xml.gz","EPGrefreshHour":96}]}`),
		"/data/Netcast/server/playlist_netcastserver_kodi": []byte("#EXTM3U\n" +
			"#EXTINF:-1 tvg-id=\"one.de\" group-title=\"News\",One News\nhttp://tv.example:8080/live/one.m3u8\n" +
			"#EXTINF:-1 group-title=\"Kids\",Toon\nhttps://tv.example/live/toon.m3u8\n"),
	}
}

// ReadBoxFile returns one of the mock box's files.
func (c *Client) ReadBoxFile(ctx context.Context, p string) ([]byte, error) {
	if c.NoBoxFiles {
		return nil, fmt.Errorf("mock: %w", webcontrol.ErrNotFound)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failReads > 0 {
		c.failReads--
		return nil, fmt.Errorf("mock: %s: timed out", p)
	}
	if p == settingsPath && c.ParentalOff {
		return []byte("config.ParentalControl.configured=false\n"), nil
	}
	if b, ok := c.boxFiles()[p]; ok {
		return append([]byte(nil), b...), nil
	}
	return nil, fmt.Errorf("mock: %s: %w", p, webcontrol.ErrNotFound)
}

// ReadBoxFileMax is ReadBoxFile with a size limit.
func (c *Client) ReadBoxFileMax(ctx context.Context, p string, max int64) ([]byte, error) {
	b, err := c.ReadBoxFile(ctx, p)
	if err == nil && int64(len(b)) > max {
		return nil, webcontrol.ErrTooLarge
	}
	return b, err
}

// ListBoxFiles lists the mock box's files in dir that match pattern.
func (c *Client) ListBoxFiles(ctx context.Context, dir, pattern string) ([]string, error) {
	if c.NoBoxFiles || c.NoFileListing {
		return nil, fmt.Errorf("mock: %w", webcontrol.ErrNotFound)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for p := range c.boxFiles() {
		if path.Dir(p) != strings.TrimSuffix(dir, "/") {
			continue
		}
		if ok, _ := path.Match(pattern, path.Base(p)); ok {
			out = append(out, path.Base(p))
		}
	}
	sort.Strings(out)
	return out, nil
}

// CanWriteBoxFiles: the mock box has the write route unless it is made not to.
func (c *Client) CanWriteBoxFiles(ctx context.Context) bool { return !c.NoBoxFiles && !c.ReadOnlyFiles }

// WriteBoxFile stores a file on the mock box, as the TV plugin's write route
// will: NoBoxFiles is a box with no file service, ReadOnlyFiles one whose
// plugin has no write route yet. CorruptWrites stores something else than
// asked, to test the read-back.
func (c *Client) WriteBoxFile(ctx context.Context, p string, data []byte) error {
	if c.NoBoxFiles {
		return fmt.Errorf("mock: %w", webcontrol.ErrNotFound)
	}
	if c.ReadOnlyFiles {
		return fmt.Errorf("mock: %w", webcontrol.ErrNeedsPlugin)
	}
	if c.OnWriteBoxFile != nil {
		c.OnWriteBoxFile(p)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.FailReadsAfterWrite > 0 && !strings.HasSuffix(p, ".dreamhub-backup") {
		c.failReads = c.FailReadsAfterWrite
	}
	if c.CorruptWrites {
		data = append(append([]byte(nil), data...), ' ')
	}
	c.boxFiles()[p] = append([]byte(nil), data...)
	return nil
}

// boxFiles is the files, made on first use; the caller holds c.mu.
func (c *Client) boxFiles() map[string][]byte {
	if c.Files == nil {
		c.Files = mockBoxFiles()
	}
	return c.Files
}
