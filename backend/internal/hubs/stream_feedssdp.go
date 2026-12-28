package hubs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
)

// Discovery for the tuner port (docs/archive/PLAN_LIVE_TV_SHARE.md, S4). Media servers
// that look for a network tuner (Plex Live TV & DVR, the way xTeVe and
// Threadfin are found) send an SSDP M-SEARCH to the multicast group
// 239.255.255.250:1900 and read the device description the answer points at.
// The port that holds a feed's tuner answers that search and serves
// /device.xml, so nobody has to type an address. The manual way stays: the
// address is still shown in the sheet, and where multicast does not reach
// (a VLAN, a container network, another subnet) nothing is found and nothing
// else changes. Not the native HDHomeRun protocol on UDP 65001.

const (
	ssdpGroup      = "239.255.255.250:1900"
	ssdpDeviceType = "urn:schemas-upnp-org:device:MediaServer:1"
	tunerDeviceXML = "device.xml"
)

// tunerUDN is the UPnP unique device name of a feed's tuner: a UUID derived
// one way from the key, stable for the feed and telling nothing about it.
func tunerUDN(key string) string {
	sum := sha256.Sum256([]byte("dreamhub-tuner-udn:" + key))
	h := hex.EncodeToString(sum[:16])
	return fmt.Sprintf("%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32])
}

type deviceDescription struct {
	XMLName     xml.Name `xml:"urn:schemas-upnp-org:device-1-0 root"`
	SpecMajor   int      `xml:"specVersion>major"`
	SpecMinor   int      `xml:"specVersion>minor"`
	URLBase     string   `xml:"URLBase"`
	DeviceType  string   `xml:"device>deviceType"`
	Friendly    string   `xml:"device>friendlyName"`
	Manufacture string   `xml:"device>manufacturer"`
	ModelName   string   `xml:"device>modelName"`
	ModelNumber string   `xml:"device>modelNumber"`
	Serial      string   `xml:"device>serialNumber"`
	UDN         string   `xml:"device>UDN"`
}

// writeDeviceXML answers /device.xml: the description a server reads after
// the SSDP answer. The name, model and ids are those of discover.json.
func writeDeviceXML(w http.ResponseWriter, name, key, base string) {
	d := deviceDescription{
		SpecMajor: 1, SpecMinor: 0, URLBase: base, DeviceType: ssdpDeviceType,
		Friendly: name, Manufacture: "DreamHub", ModelName: "HDTC-2US", ModelNumber: "HDTC-2US",
		Serial: tunerDeviceID(key), UDN: "uuid:" + tunerUDN(key),
	}
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(d)
}

// ssdpTargets are the search targets a tuner answers, besides its own uuid.
func ssdpTargets(udn string) []string {
	return []string{"ssdp:all", "upnp:rootdevice", ssdpDeviceType, "uuid:" + udn}
}

// searchTarget reads the ST header of an M-SEARCH datagram ("" when the
// datagram is not one).
func searchTarget(b []byte) string {
	text := string(b)
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(lines[0])), "M-SEARCH") {
		return ""
	}
	for _, l := range lines[1:] {
		k, v, ok := strings.Cut(l, ":")
		if ok && strings.EqualFold(strings.TrimSpace(k), "ST") {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// ssdpReply is the unicast answer to one search target.
func ssdpReply(location, udn, st string) []byte {
	usn := "uuid:" + udn
	if st != "uuid:"+udn {
		usn += "::" + st
	}
	return []byte("HTTP/1.1 200 OK\r\n" +
		"CACHE-CONTROL: max-age=1800\r\n" +
		"EXT:\r\n" +
		"LOCATION: " + location + "\r\n" +
		"SERVER: DreamHub UPnP/1.0\r\n" +
		"ST: " + st + "\r\n" +
		"USN: " + usn + "\r\n\r\n")
}

// serveSSDP answers searches arriving on conn until it is closed. udn says
// the device's name now ("" when no feed holds the port: no answer);
// location says where the description lives for a searcher at remote, using
// the local address that searcher can reach.
func serveSSDP(conn net.PacketConn, udn func() string, location func(remote net.Addr) string, log *slog.Logger) {
	buf := make([]byte, 2048)
	for {
		n, remote, err := conn.ReadFrom(buf)
		if err != nil {
			return
		}
		st := searchTarget(buf[:n])
		if st == "" {
			continue
		}
		id := udn()
		if id == "" {
			continue
		}
		match := false
		for _, t := range ssdpTargets(id) {
			if strings.EqualFold(t, st) {
				match = true
				break
			}
		}
		if !match {
			continue
		}
		loc := location(remote)
		if loc == "" {
			continue
		}
		// Reply for ssdp:all as for the root device, as UPnP devices do.
		reply := st
		if strings.EqualFold(st, "ssdp:all") {
			reply = "upnp:rootdevice"
		}
		if _, err := conn.WriteTo(ssdpReply(loc, id, reply), remote); err != nil && log != nil {
			log.Debug("ssdp reply failed", "error", err)
		}
	}
}

// localAddrFor is the address of this machine that a peer at remote reaches
// it on: the source address of a route toward it. "" when there is none.
func localAddrFor(remote net.Addr) string {
	ua, ok := remote.(*net.UDPAddr)
	if !ok {
		return ""
	}
	c, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: ua.IP, Port: ua.Port})
	if err != nil {
		return ""
	}
	defer c.Close()
	if la, ok := c.LocalAddr().(*net.UDPAddr); ok && la.IP != nil && !la.IP.IsUnspecified() {
		return la.IP.String()
	}
	return ""
}

// startSSDP joins the SSDP group and answers searches for the tuner on tcpPort
// until stop is called. A machine or network without multicast gets an
// info line and no discovery — the address typed by hand still works.
func startSSDP(tcpPort int, udn func() string, log *slog.Logger) (stop func()) {
	group, err := net.ResolveUDPAddr("udp4", ssdpGroup)
	if err == nil {
		var conn *net.UDPConn
		conn, err = net.ListenMulticastUDP("udp4", nil, group)
		if err == nil {
			ctx, cancel := context.WithCancel(context.Background())
			go serveSSDP(conn, udn, func(remote net.Addr) string {
				ip := localAddrFor(remote)
				if ip == "" {
					return ""
				}
				return "http://" + net.JoinHostPort(ip, strconv.Itoa(tcpPort)) + "/" + tunerDeviceXML
			}, log)
			go func() { <-ctx.Done(); _ = conn.Close() }()
			if log != nil {
				log.Info("tuner discovery (SSDP) listening", "group", ssdpGroup)
			}
			return cancel
		}
	}
	if log != nil {
		log.Info("tuner discovery (SSDP) is not available here; the tuner's address still works by hand", "error", err)
	}
	return func() {}
}
