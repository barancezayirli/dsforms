package rules

import (
	"net"
	"net/mail"
	"strings"
	"unicode"

	"github.com/barancezayirli/formward/internal/screen/internal/addr"
)

// CanMatch says whether some message can ever match a rule: one with a real
// address, a real IP address or a text. It stands beside matches, which it
// follows type by type, so that a rule is called dead only when it is.
//
// A keyword works however it is written, one letter or capitals, since the
// scorer reads it without regard to either. A range with host bits works, since
// matching reads the range and ignores them.
func CanMatch(r Rule) bool {
	switch r.Type {
	case TypeEmail:
		normal, ok := addr.Canonical(r.Value)
		return ok && normal == addr.Dotless(r.Value) && strings.Index(normal, "@") > 0 && real(normal)
	case TypeDomain:
		// The domain itself, or one below it.
		for _, probe := range []string{"ada@" + r.Value, "ada@mail." + r.Value} {
			if real(probe) && addr.InDomain(probe, r.Value) {
				return true
			}
		}
		return false
	case TypeIP:
		ip := net.ParseIP(r.Value)
		return ip != nil && ip.String() == r.Value
	case TypeCIDR:
		_, _, err := net.ParseCIDR(r.Value)
		return err == nil
	case TypeKeyword:
		return strings.TrimSpace(r.Value) != ""
	}
	return false
}

// MatchesText says whether a rule for an email matches a field with exactly its
// text, also when that is no address anyone can write from.
func MatchesText(r Rule) bool {
	normal, ok := addr.Canonical(r.Value)
	return r.Type == TypeEmail && ok && normal == addr.Dotless(r.Value)
}

// real says whether a mail program reads an address as itself, once it has the
// quotes it needs, and it holds no blank.
func real(address string) bool {
	if strings.ContainsFunc(address, func(c rune) bool { return unicode.IsSpace(c) || unicode.IsControl(c) }) {
		return false
	}
	a, err := mail.ParseAddress((&mail.Address{Address: address}).String())
	return err == nil && a.Address == address
}
