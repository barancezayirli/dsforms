// Package logline is what a line of the log may name of what came from outside.
package logline

import (
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// ID is how a line of the log names an id that came with a request and that nothing was
// found by yet: as it is where it has the form of our ids, a UUID with its dashes, and
// otherwise not at all, since it can be anything that somebody typed.
func ID(id string) string {
	if len(id) == 36 && uuid.Validate(id) == nil {
		return id
	}
	return "(no id of ours)"
}

// zoneName is the zone of an IPv6 address as a system names an interface. netip takes any
// words for one.
var zoneName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,15}$`)

// Address is how a line of the log names where a request came from, which a header can say:
// as it came where it is an IP address, with a port or without one, and otherwise not at all.
func Address(address string) string {
	ip, err := netip.ParseAddr(address)
	if err != nil {
		with, errPort := netip.ParseAddrPort(address)
		ip, err = with.Addr(), errPort
	}
	if err != nil || ip.Zone() != "" && !zoneName.MatchString(ip.Zone()) {
		return "(no address)"
	}
	return address
}

// Name is how a line of the log names a person by their name: as it is, and in quotes with
// all that is no letter written out where it has such a character or a quote.
func Name(name string) string {
	if !utf8.ValidString(name) || strings.ContainsFunc(name, func(r rune) bool { return r == '"' || !unicode.IsPrint(r) }) {
		return strconv.Quote(name)
	}
	return name
}
