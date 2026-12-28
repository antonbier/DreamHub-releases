// Package extnet is the only way declarative extensions (extdecl) reach the
// network. It enforces the host policy of DECLARATIVE_EXTENSIONS_PLAN.md
// "Host policy and secrets": private addresses only (public ones only when
// the extension says "internet" and lists the host), never loopback,
// link-local or the box's own addresses; the address is resolved and checked
// at connect time; no redirects to other hosts; 5 s, 64 KB, 20 requests a
// minute per extension, 4 at a time.
package extnet

import (
	"net/netip"
	"regexp"
	"strings"
)

// Reason says why an address is refused ("" = fine).
type Reason string

const (
	ReasonOK          Reason = ""
	ReasonLoopback    Reason = "loopback"
	ReasonLinkLocal   Reason = "link-local"
	ReasonUnspecified Reason = "unspecified"
	ReasonMulticast   Reason = "multicast"
	ReasonReserved    Reason = "reserved"
	ReasonOwn         Reason = "own address"
	ReasonZone        Reason = "zone"
	ReasonPublic      Reason = "public"
)

var (
	reservedV4 = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"), // includes the broadcast address
	}
	nat64     = netip.MustParsePrefix("64:ff9b::/96")
	nat64b    = netip.MustParsePrefix("64:ff9b:1::/48")
	sixToFour = netip.MustParsePrefix("2002::/16")
	v4Compat  = netip.MustParsePrefix("::/96")
	teredo    = netip.MustParsePrefix("2001::/32")
)

// embeddedV4 extracts an IPv4 address an IPv6 address carries (mapped,
// NAT64, 6to4), so "::ffff:127.0.0.1" and "64:ff9b::7f00:1" are judged as
// the IPv4 address they really are.
func embeddedV4(a netip.Addr) (netip.Addr, bool) {
	if a.Is4() {
		return a, true
	}
	if a.Is4In6() {
		return a.Unmap(), true
	}
	b := a.As16()
	switch {
	case nat64.Contains(a):
		return netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}), true
	case sixToFour.Contains(a):
		return netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}), true
	}
	return netip.Addr{}, false
}

// Classify judges one resolved address. own is the set of the box's own
// addresses (already unmapped). internet lifts only the "public" refusal.
func Classify(a netip.Addr, own map[netip.Addr]bool, internet bool) Reason {
	if !a.IsValid() {
		return ReasonReserved
	}
	if a.Zone() != "" {
		return ReasonZone
	}
	if own[a] || own[a.Unmap()] {
		return ReasonOwn
	}
	if v4, ok := embeddedV4(a); ok && v4 != a {
		if own[v4] {
			return ReasonOwn
		}
		if r := Classify(v4, own, internet); r != ReasonOK {
			return r
		}
		if a.Is4In6() {
			return ReasonOK
		}
		// NAT64 / 6to4 wrappers of a private address: the v6 form itself is
		// not private, so treat it as a public-looking address.
		if !internet {
			return ReasonPublic
		}
		return ReasonOK
	}
	a = a.Unmap()
	switch {
	case a.IsLoopback():
		return ReasonLoopback
	case a.IsUnspecified():
		return ReasonUnspecified
	case a.IsLinkLocalUnicast(), a.IsLinkLocalMulticast():
		return ReasonLinkLocal
	case a.IsMulticast(), a.IsInterfaceLocalMulticast():
		return ReasonMulticast
	}
	if a.Is4() {
		for _, p := range reservedV4 {
			if p.Contains(a) {
				return ReasonReserved
			}
		}
	} else if v4Compat.Contains(a) || nat64b.Contains(a) || teredo.Contains(a) {
		return ReasonReserved
	}
	if !a.IsPrivate() && !internet {
		return ReasonPublic
	}
	return ReasonOK
}

var numericName = regexp.MustCompile(`^(0[xX][0-9a-fA-F.]*|[0-9.]+)$`)

// ambiguousName reports a "host name" that is really a numeric spelling
// ("2130706433", "0x7f.1", "127.1", "0177.0.0.1") that some resolvers turn
// into an address. Such names are refused before any lookup.
func ambiguousName(h string) bool {
	return numericName.MatchString(h) || strings.HasSuffix(h, ".") && numericName.MatchString(strings.TrimSuffix(h, "."))
}
