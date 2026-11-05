package pinger

import (
	"fmt"
	"net"
	"syscall"
)

func mustCIDR(value string) *net.IPNet {
	_, network, err := net.ParseCIDR(value)
	if err != nil {
		panic(err)
	}
	return network
}

var nonPublicPrefixes = []*net.IPNet{
	mustCIDR("100.64.0.0/10"),      // CGNAT
	mustCIDR("192.0.2.0/24"),       // TEST-NET-1
	mustCIDR("198.51.100.0/24"),    // TEST-NET-2
	mustCIDR("203.0.113.0/24"),     // TEST-NET-3
	mustCIDR("198.18.0.0/15"),      // benchmarking
	mustCIDR("192.0.0.0/24"),       // IETF protocol assignments
	mustCIDR("192.88.99.0/24"),     // 6to4 relay anycast
	mustCIDR("240.0.0.0/4"),        // reserved
	mustCIDR("255.255.255.255/32"), // limited broadcast
}

// isBlockedIP reports whether a discovered target resolves to a non-public
// address. Discovered addresses come from an untrusted public listing, so the
// pinger must not be usable as an internal port scanner.
func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return true
	}
	for _, prefix := range nonPublicPrefixes {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

// blockPrivateControl is a net.Dialer.Control hook that inspects the resolved
// IP, not the hostname, so DNS rebinding cannot bypass the filter.
func blockPrivateControl(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if isBlockedIP(ip) {
		return fmt.Errorf("refusing to dial non-public discovered address %s", ip)
	}
	return nil
}
