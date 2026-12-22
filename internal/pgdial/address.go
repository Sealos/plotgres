package pgdial

import (
	"encoding/binary"
	"net/netip"
	"slices"
)

// refusedNetworks can never hold a database, but do hold services that trust
// every caller on the machine, above all the credentials of cloud providers.
var refusedNetworks = parsePrefixes(
	"0.0.0.0/8", "::/128", // unspecified, which connects to this machine
	"169.254.0.0/16", "fe80::/10", // link-local, including most metadata services
	"224.0.0.0/4", "255.255.255.255/32", "ff00::/8", // multicast and broadcast
	"100.100.100.200/32", // Alibaba Cloud metadata
	"168.63.129.16/32",   // Azure platform services
	"192.0.0.192/32",     // Oracle Cloud Classic metadata
	"fd00:ec2::/32",      // AWS metadata and container credentials
	"fd20:ce::254/128",   // Google Cloud metadata
	"fd00:42::42/128",    // Scaleway metadata
)

func parsePrefixes(values ...string) []netip.Prefix {
	prefixes := make([]netip.Prefix, len(values))
	for i, value := range values {
		prefixes[i] = netip.MustParsePrefix(value)
	}
	return prefixes
}

// refused reports whether address, or an IPv4 address it stands for, is one that
// no configuration can allow.
//
// An address can stand for several IPv4 addresses, of which only the gateway
// knows the right one. Then any that would be dangerous to reach refuses it:
// link-local, metadata, or loopback, which is the gateway itself. This also refuses
// some harmless addresses, which is the safe mistake. Those that merely cannot
// hold a database prove only that the guess is wrong, so they refuse the address
// if there is no better guess. Apart from multicast, that is 0.0.0.0/8: a place
// that is not used holds zeros, so every address has such guesses.
func refused(address netip.Addr) bool {
	if inRefusedNetwork(address.WithZone("").Unmap()) {
		return true
	}
	forms := embeddedIPv4(address)
	useless := 0
	for _, form := range forms {
		switch {
		case thisNetwork.Contains(form), form.IsMulticast(), form == broadcast:
			useless++
		case form.IsLoopback(), inRefusedNetwork(form):
			return true
		}
	}
	return useless > 0 && useless == len(forms)
}

func inRefusedNetwork(address netip.Addr) bool {
	return slices.ContainsFunc(refusedNetworks, func(n netip.Prefix) bool { return n.Contains(address) })
}

var (
	thisNetwork    = netip.MustParsePrefix("0.0.0.0/8")
	broadcast      = netip.MustParseAddr("255.255.255.255")
	ipv4Compatible = netip.MustParsePrefix("::/96")
	nat64          = netip.MustParsePrefix("64:ff9b::/96")
	nat64Local     = netip.MustParsePrefix("64:ff9b:1::/48")
	sixToFour      = netip.MustParsePrefix("2002::/16")
)

// embeddedIPv4 returns the IPv4 addresses that a gateway could translate an IPv6
// address to.
func embeddedIPv4(address netip.Addr) []netip.Addr {
	b := address.As16()
	last := netip.AddrFrom4([4]byte(b[12:]))
	switch address = address.WithZone(""); {
	case address.Is4In6() || address.Is4():
		return nil // Unmap covers them.
	case ipv4Compatible.Contains(address) && binary.BigEndian.Uint32(b[12:]) > 1, nat64.Contains(address):
		return []netip.Addr{last}
	case nat64Local.Contains(address):
		// RFC 6052 places the address differently for each prefix length that an
		// operator can choose within this range.
		return []netip.Addr{
			last,
			netip.AddrFrom4([4]byte{b[6], b[7], b[9], b[10]}),
			netip.AddrFrom4([4]byte{b[7], b[9], b[10], b[11]}),
			netip.AddrFrom4([4]byte(b[9:13])),
		}
	case sixToFour.Contains(address):
		return []netip.Addr{netip.AddrFrom4([4]byte(b[2:6]))}
	default:
		return nil
	}
}
