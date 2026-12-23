package ratelimit

import (
	"net"
	"net/netip"
	"strings"
)

// unreadable is the one place of every address that can't be read, so that nobody makes up
// many.
const unreadable = "unreadable"

// Place is who an address counts as on the hosted service, wherever something is counted by
// where it comes from: one address of IPv4, and of IPv6 the 64 bits that one connection has.
func Place(address string) string {
	address = strings.TrimSpace(address)
	if host, _, err := net.SplitHostPort(address); err == nil {
		address = host
	}
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return unreadable
	}
	ip = ip.WithZone("").Unmap()
	if ip.Is4() {
		return ip.String()
	}
	network, err := ip.Prefix(64)
	if err != nil {
		return unreadable
	}
	return network.String()
}
