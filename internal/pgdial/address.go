package pgdial

import (
	"encoding/binary"
	"fmt"
	"net/netip"
)

// The kinds of addresses that are refused, for people.
const (
	unspecified = "an unspecified address, which means the machine itself"
	linkLocal   = "a link-local address, where cloud providers keep credentials"
	multicast   = "a multicast or broadcast address, which cannot be one database"
	metadata    = "an address where a cloud provider keeps credentials or other services"
)

// refusedNetworks can never hold a database, but do hold services that trust
// every caller on the machine, above all the credentials of cloud providers.
var refusedNetworks = []struct {
	netip.Prefix
	kind string
}{
	// Linux connects to this machine for 0.0.0.0. See thisNetwork for the rest of 0.0.0.0/8.
	{netip.MustParsePrefix("0.0.0.0/32"), unspecified},
	{netip.MustParsePrefix("::/128"), unspecified},
	{netip.MustParsePrefix("169.254.0.0/16"), linkLocal}, // most metadata services
	{netip.MustParsePrefix("fe80::/10"), linkLocal},
	{netip.MustParsePrefix("224.0.0.0/4"), multicast},
	{netip.MustParsePrefix("255.255.255.255/32"), multicast},
	{netip.MustParsePrefix("ff00::/8"), multicast},
	{netip.MustParsePrefix("100.100.100.200/32"), metadata}, // Alibaba Cloud
	{netip.MustParsePrefix("168.63.129.16/32"), metadata},   // Azure platform services
	{netip.MustParsePrefix("192.0.0.192/32"), metadata},     // Oracle Cloud Classic
	{netip.MustParsePrefix("fd00:ec2::/32"), metadata},      // AWS, also container credentials
	{netip.MustParsePrefix("fd20:ce::254/128"), metadata},   // Google Cloud
	{netip.MustParsePrefix("fd00:42::42/128"), metadata},    // Scaleway
}

// alwaysRefused returns the kind of address if it, or an IPv4 address it stands
// for, is one that no configuration can allow. Otherwise it returns nothing.
//
// An address can stand for several IPv4 addresses, of which only the gateway
// knows the right one. Then any that would be dangerous to reach refuses it:
// link-local, metadata, or loopback, which is the gateway itself. This also refuses
// some harmless addresses, which is the safe mistake. Those that merely cannot
// hold a database prove only that the guess is wrong, so they refuse the address
// if there is no better guess. Apart from multicast, that is 0.0.0.0/8: a place
// that is not used holds zeros, so every address has such guesses.
func alwaysRefused(address netip.Addr) (kind string) {
	if kind := refusedKind(address.WithZone("").Unmap()); kind != "" {
		return kind
	}
	forms := embeddedIPv4(address)
	useless := 0
	for _, form := range forms {
		kind := refusedKind(form)
		switch {
		case thisNetwork.Contains(form), form.IsMulticast(), form == broadcast:
			useless++
		case form.IsLoopback():
			return fmt.Sprintf("an address that can stand for %s, the gateway itself", form)
		case kind != "":
			return fmt.Sprintf("an address that can stand for %s, %s", form, kind)
		}
	}
	if useless > 0 && useless == len(forms) {
		return "an address that stands for an IPv4 address which cannot be a database"
	}
	return ""
}

func refusedKind(address netip.Addr) string {
	for _, network := range refusedNetworks {
		if network.Contains(address) {
			return network.kind
		}
	}
	return ""
}

var (
	// thisNetwork is reserved, and only software on the same computer uses it. OrbStack
	// gives such an address to host.docker.internal. Since version 5.3, Linux treats
	// all of it as ordinary addresses, except 0.0.0.0.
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
