package extdecl

import (
	"context"
	"fmt"
	"net"
	"net/netip"
)

// SendMagicPacket is the production Actions.WOL: a UDP datagram of six 0xFF
// bytes and the MAC sixteen times, to port 9 of broadcast (the zero address:
// the limited broadcast 255.255.255.255). The caller has already refused a
// broadcast address that is loopback, own, public or otherwise reserved.
func SendMagicPacket(ctx context.Context, mac net.HardwareAddr, broadcast netip.Addr) error {
	if len(mac) != 6 {
		return fmt.Errorf("extdecl: not an Ethernet address")
	}
	pkt := make([]byte, 0, 102)
	for i := 0; i < 6; i++ {
		pkt = append(pkt, 0xFF)
	}
	for i := 0; i < 16; i++ {
		pkt = append(pkt, mac...)
	}
	dst := "255.255.255.255"
	if broadcast.IsValid() {
		dst = broadcast.String()
	}
	var d net.Dialer
	c, err := d.DialContext(ctx, "udp4", net.JoinHostPort(dst, "9"))
	if err != nil {
		return err
	}
	defer c.Close()
	_, err = c.Write(pkt)
	return err
}
