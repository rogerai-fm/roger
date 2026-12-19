package netpriv

// vet.go is the address guard for a URL someone else chose (a model in the harness web fetch,
// an upstream naming a generated file for a media station). It sits here, in the leaf, so the
// node and sharing path can use it without linking internal/harness (docs/media-api.md RR12).

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// blockedNets is the deny-list applied ON TOP of the "must be global unicast" rule. Go's
// IsPrivate/IsLoopback/IsLinkLocal predicates miss several ranges that are very much
// internal in practice, and several IPv6 forms EMBED an IPv4 address that would otherwise
// skip the v4 predicates entirely:
//
//	100.64.0.0/10     carrier-grade NAT - also where tailnets and some managed-Kubernetes
//	                  node ranges live, the highest-value miss (refused by its internal/netpriv
//	                  class, CGNAT, in VetIP rather than listed here)
//	64:ff9b::/96      NAT64 well-known prefix: on an IPv6-only network this reaches
//	                  169.254.169.254 (cloud metadata) as 64:ff9b::a9fe:a9fe
//	2002::/16         6to4, which embeds an arbitrary IPv4 address
//	::/96             deprecated IPv4-compatible ::a.b.c.d (To4 only normalizes ::ffff:)
//	::ffff:0:0:0/96   the SIIT IPv4-translated form of the same trick
//	2001::/32         Teredo tunneling
//	192.0.0.0/24      IETF protocol assignments · 198.18.0.0/15 benchmarking
//	240.0.0.0/4       reserved · fec0::/10 deprecated site-local
//	the TEST-NET / documentation ranges, which no real fetch should target
var blockedNets = []netip.Prefix{
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("::ffff:0:0:0/96"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("fec0::/10"),
}

// VetIP reports why a fetch may not reach ip (loopback, private, link-local, CGNAT, reserved,
// not global unicast), or nil when it may. It is the one address guard for a URL someone else
// chose: the harness web fetch and a media station fetching a generated file
// (internal/agent, node_share.feature N5) both call it, so the blocked classes cannot drift
// apart, and the station does not have to link the tool-executing harness to use it.
//
// The posture is ALLOW-LIST first: an address must be global unicast (which excludes
// loopback, link-local, unspecified, multicast, and broadcast in one rule), and must then
// not fall in any blockedNets range. A deny-list alone kept missing tunnel and
// shared-address-space forms.
func VetIP(ip net.IP) error {
	if ip == nil {
		return errors.New("blocked address: unparsable")
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return fmt.Errorf("blocked address %s (unparsable)", ip)
	}
	addr = addr.Unmap() // ::ffff:a.b.c.d is vetted as the v4 address it carries
	switch class := ClassifyAddr(addr); {
	case class == Loopback:
		return fmt.Errorf("blocked address %s (loopback is not fetchable)", ip)
	case class == Private || class == ULA:
		return fmt.Errorf("blocked address %s (private ranges are not fetchable)", ip)
	case class == LinkLocal || addr.IsLinkLocalMulticast():
		return fmt.Errorf("blocked address %s (link-local / metadata space is not fetchable)", ip)
	case class == CGNAT:
		return fmt.Errorf("blocked address %s (reserved or internal range 100.64.0.0/10)", ip)
	case !addr.IsGlobalUnicast():
		// Unspecified, multicast, and 255.255.255.255 all land here.
		return fmt.Errorf("blocked address %s (not a global unicast address)", ip)
	}
	for _, n := range blockedNets {
		if n.Contains(addr) {
			return fmt.Errorf("blocked address %s (reserved or internal range %s)", ip, n)
		}
	}
	return nil
}

// ParseLooseIP parses the numeric host forms the C resolver (inet_aton) accepts but
// net.ParseIP does not: 32-bit decimal (2130706433), hex (0x7f000001), octal
// (017700000001), and short dotted forms (127.1). Without this, "http://2130706433/"
// would skip the IP check, resolve through the system resolver, and reach 127.0.0.1.
// Returns nil for anything that is not purely numeric - real hostnames go to DNS, whose
// answers are vetted anyway, so declining here is always safe.
func ParseLooseIP(host string) net.IP {
	if ip := net.ParseIP(host); ip != nil {
		return ip
	}
	parts := strings.Split(host, ".")
	if len(parts) == 0 || len(parts) > 4 {
		return nil
	}
	vals := make([]uint64, 0, len(parts))
	for _, p := range parts {
		v, ok := parseLooseNum(p)
		if !ok {
			return nil
		}
		vals = append(vals, v)
	}
	// The last part absorbs the remaining bytes (a.b => a.0.0.b's low 24 bits, etc).
	var addr uint64
	last := vals[len(vals)-1]
	lead := vals[:len(vals)-1]
	for _, v := range lead {
		if v > 0xff {
			return nil
		}
	}
	maxLast := uint64(1) << (8 * (4 - uint(len(lead))))
	if last >= maxLast {
		return nil
	}
	for i, v := range lead {
		addr |= v << (8 * (3 - uint(i)))
	}
	addr |= last
	return net.IPv4(byte(addr>>24), byte(addr>>16), byte(addr>>8), byte(addr))
}

// parseLooseNum parses one inet_aton component: 0x/0X hex, leading-0 octal, else decimal.
func parseLooseNum(s string) (uint64, bool) {
	if s == "" {
		return 0, false
	}
	base := 10
	switch {
	case len(s) > 2 && (strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X")):
		base, s = 16, s[2:]
	case len(s) > 1 && s[0] == '0':
		base, s = 8, s[1:]
	}
	v, err := strconv.ParseUint(s, base, 64)
	if err != nil || v > 0xffffffff {
		return 0, false
	}
	return v, true
}
