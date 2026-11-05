package pinger

import (
	"fmt"
	"net"
	"syscall"
)

var cgnat = func() *net.IPNet {
	_, network, err := net.ParseCIDR("100.64.0.0/10")
	if err != nil {
		panic(err)
	}
	return network
}()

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
	return cgnat.Contains(ip)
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
