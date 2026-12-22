package pgdial

import (
	"net/netip"
	"testing"
)

func TestRefusedAddresses(t *testing.T) {
	for _, address := range []string{
		"0.0.0.0", "0.1.2.3", "::",
		"169.254.0.1", "169.254.169.254", "169.254.170.2", "fe80::1", "fe80::1%eth0", "febf::1", "fe80::a9fe:a9fe",
		"224.0.0.1", "239.255.255.255", "255.255.255.255", "ff02::1",
		"100.100.100.200", "168.63.129.16", "192.0.0.192", "fd00:ec2::254", "fd00:ec2::23", "fd20:ce::254", "fd00:42::42",
		"::ffff:169.254.169.254", "::ffff:0.0.0.0", "::ffff:100.100.100.200", "::ffff:a9fe:a9fe%eth0",
		"64:ff9b::169.254.169.254", "64:ff9b::a9fe:a9fe", "64:ff9b::168.63.129.16",
		"64:ff9b:1::169.254.169.254", "64:ff9b:1:a9fe:a9:fe00::", "64:ff9b:1:fea9:fe:a9fe::", "64:ff9b:1::a9:fea9:fe00:0",
		"::169.254.169.254", "2002:a9fe:a9fe::1",
		"64:ff9b:1::", "64:ff9b:1::1", "64:ff9b:1:a9fe:a9:fe00:a00:5", "64:ff9b::1",
	} {
		if !refused(netip.MustParseAddr(address)) {
			t.Errorf("%s is not refused", address)
		}
	}
	for _, address := range []string{
		"127.0.0.1", "::1", "10.0.0.5", "172.17.0.1", "192.168.1.10", "100.64.0.1", "203.0.113.7",
		"fd12:3456::1", "2001:db8::1", "::ffff:10.0.0.5", "64:ff9b::10.0.0.5", "64:ff9b:1::a00:5", "64:ff9b:1::10.0.0.5", "64:ff9b:1:a00:0:500::", "64:ff9b:1::192.168.1.10", "169.253.255.255", "fec0::1",
	} {
		if refused(netip.MustParseAddr(address)) {
			t.Errorf("%s is refused", address)
		}
	}
}
