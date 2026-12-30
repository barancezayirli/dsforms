// Package addr owns what counts as an email address in a submission, and who
// counts as its sender.
//
// It exists because that definition was previously split three ways — the HTTP
// handler decided validity, the store decided the stored form, and the matcher
// decided the comparison form — and a filter bypass was found in the seam
// between them in three consecutive review rounds, each one a layer beneath the
// last fix. There is now one definition, and this package is it.
//
// It is sealed under internal/screen/internal, so nothing outside the screening
// decision can construct, normalise or compare an address. That is a compiler
// rule, not a convention: the three-way split cannot be recreated.
package addr

import (
	"net/mail"
	"slices"
	"strings"
	"unicode"

	"github.com/barancezayirli/formward/internal/sender"
)

// SenderState describes how well a submission identifies who sent it.
type SenderState int

const (
	// SenderNone means no field named "email". Legal: not every form has one.
	SenderNone SenderState = iota
	// SenderOne means exactly one, and its value is the sender.
	SenderOne
	// SenderAmbiguous means two or more fields claim to be the sender.
	SenderAmbiguous
)

// SenderAddress resolves the single field that identifies the submitter,
// returning its raw value.
//
// The returned address is non-empty only when the state is SenderOne; every
// other state returns "". That is what makes `addr, _ := SenderAddress(data)`
// safe rather than a bypass — a caller who ignores the state gets nothing, not a
// guess. It is a contract, not an implementation detail: returning a "best
// effort" address for the ambiguous case, say for a log line, would silently
// reopen the hole every caller relies on this to close. It is the one definition of "the sender" in this
// codebase; both the allow-rule matcher here and the submit handler's email
// validation call it, so the two cannot drift.
//
// Ambiguity is unresolved, not resolved-arbitrarily. HTTP field names are
// case-sensitive, so "email" and "Email" are two distinct fields that one
// submission can carry at once. Picking a winner between them — by case, by sort
// order, by map iteration — hands an attacker the choice of which value we read,
// and every tie-break has a side they can land on. Two claimants therefore means
// we do not know who sent this.
//
// That matters because of what the caller does next. An allow rule is
// permissive: it skips the block list and all content scoring. A permissive rule
// must never fire on a guess, so SenderAmbiguous denies the match. A block rule
// is restrictive and keeps scanning every field via allAddresses — a spammer
// will not helpfully put their address in the field we check.
func SenderAddress(data map[string]string) (string, SenderState) {
	var (
		addr  string
		found int
	)
	for k, v := range data {
		if strings.EqualFold(k, "email") {
			found++
			addr = v
		}
	}
	switch found {
	case 0:
		return "", SenderNone
	case 1:
		return addr, SenderOne
	default:
		return "", SenderAmbiguous
	}
}

// SenderAt is SenderAddress, where the form says that the address of a message without the
// field "email" stands in the field at.
func SenderAt(data map[string]string, at string) (string, SenderState) {
	value, state := SenderAddress(data)
	if state == SenderNone && at != "" {
		if value, ok := data[at]; ok {
			return value, SenderOne
		}
	}
	return value, state
}

// Canonical reduces a value to the one form addresses are compared in,
// or reports that it is not an address.
//
// This is the single definition. Rule storage (Validate), submission matching
// (allAddresses, senderAddresses) both go through it, because the package
// previously held three different answers to
// "what is an address" and each gap between them was a filter bypass:
//
//   - Validate parsed with mail.ParseAddress, which accepts RFC 5322
//     display-name form. Matching used a shape test that rejected any value
//     containing a space. So "Bot <bot@example.com>" validated, stored, and
//     displayed as the sender while being invisible to every block rule — one
//     token the spammer controls, defeating email and domain rules permanently.
//   - Both folded with strings.ToLower, which is not injective into ASCII:
//     U+0130 lowers to "i" and U+212A (Kelvin) to "k", so "MİKE@works.com"
//     matched an allow rule for "mike@works.com" and skipped the block list and
//     all scoring.
//
// Folding is ASCII-only for that reason. Two values match only if they are the
// same address in bytes once ASCII case is normalised — no Unicode spelling can
// collide with an operator's rule.
//
// The parser runs first so every form Validate accepts is also recognisable in a
// submission. The shape test remains as a fallback so unifying on the parser
// cannot lose block coverage the old test had for values the parser rejects.
func Canonical(v string) (string, bool) {
	c, ok := reduce(v)
	if !ok {
		return "", false
	}
	// An address has one normal form, the same however often it is made. A value
	// whose form reads as another address, such as a name in two pairs of
	// quotes, has none: a rule made of it would be for somebody else.
	if again, ok := reduce(c); !ok || again != c {
		return "", false
	}
	return c, true
}

// reduce reads a value once: as a mail program does, and as it stands when that
// can't be read.
func reduce(v string) (string, bool) {
	v = Dotless(strings.TrimSpace(v))
	if addr, err := mail.ParseAddress(v); err == nil {
		return shaped(sender.ASCIILower(addr.Address))
	}
	return shaped(sender.ASCIILower(v))
}

// Dotless is a value without the dot at the end of a whole domain name, so that
// an address is compared alike with it and without. It stays where the domain
// would be left without any, which 1.3.0 took for an address with it.
func Dotless(v string) string {
	d := sender.WithoutDot(v)
	if strings.Contains(d[strings.LastIndex(d, "@")+1:], ".") {
		return d
	}
	return v
}

// InDomain says whether a value holds an address of a domain, or of one below
// it. It takes what version 1.3.0 took, which refused only a space, a tab and a
// new line, and every address a mail program reads with a blank or an "@" in
// quotes before the "@". It only compares, so it is wider than Canonical, which
// says what may become a rule.
func InDomain(v, domain string) bool {
	return slices.ContainsFunc(Hosts(v), func(host string) bool { return Below(host, domain) })
}

// Hosts are the domains of the addresses that InDomain reads in a value, for who asks about
// several domains and reads the value once.
func Hosts(v string) []string {
	v = strings.TrimSpace(v)
	if d := Dotless(v); d != v {
		return append(hosts(d), hosts(v)...)
	}
	return hosts(v)
}

// hosts is Hosts for a value as it stands.
func hosts(v string) (out []string) {
	if a, err := mail.ParseAddress(v); err == nil {
		v = a.Address
		at := strings.LastIndex(v, "@")
		if strings.ContainsAny(v[:max(at, 0)], " \t@") {
			out = append(out, sender.ASCIILower(v[at+1:]))
		}
	}
	// Prose that mentions an address, or a list of them, is no address.
	v = sender.ASCIILower(v)
	if strings.Count(v, "@") != 1 || strings.ContainsAny(v, " \t\n") {
		return out
	}
	if host := v[strings.Index(v, "@")+1:]; strings.Contains(host, ".") {
		out = append(out, host)
	}
	return out
}

// Below says whether a host is the domain or one below it. It is anchored on a
// dot, so that "example.ru" does not take "notexample.ru" with it.
func Below(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

// blank is a blank or a control character, of any script.
func blank(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }

// shaped is the conservative "is this an address at all" test. The dot
// requirement matters because allAddresses runs this over every field value of
// every submission: without it, arbitrary "a@b" tokens in prose would start
// counting as addresses.
func shaped(v string) (string, bool) {
	ok := strings.Count(v, "@") == 1 &&
		!strings.ContainsFunc(v, blank) &&
		strings.Contains(v[strings.LastIndex(v, "@")+1:], ".")
	if !ok {
		return "", false
	}
	return v, true
}

// DropEmptySender takes away the sender's field when it was sent empty: that is
// no address at all, so the message is as one without the field. Ask SenderValid
// first, which refuses fields under two names, such as "email" and "Email".
// posted is every value that was sent under each name, of which fields holds what
// is kept: the first that is filled in. It says false, and takes nothing, for a
// field kept empty under a name with a value that is filled in.
func DropEmptySender(fields map[string]string, posted map[string][]string) bool {
	if value, state := SenderAddress(fields); state != SenderOne || !sender.Blank(value) {
		return true
	}
	for k := range fields {
		if !strings.EqualFold(k, "email") {
			continue
		}
		if slices.ContainsFunc(posted[k], func(v string) bool { return !sender.Blank(v) }) {
			return false
		}
		delete(fields, k)
	}
	return true
}

// SenderValid reports whether a submission names exactly one well-formed sender.
//
// Absent is valid — not every form has an email field — and so is a field left
// empty (GRD-D27). Ambiguous is not: two
// fields both claiming to be the sender means the submitter picks which value is
// read, and every tie-break has a side they can land on.
//
// This parses rather than calling Canonical, and the difference is deliberate.
// Canonical answers "what is the comparable form" and requires a dot after the @
// because it runs over every field of every submission and must not treat prose
// tokens as addresses. Validity asks "did the visitor type an address", and an
// intranet form posting user@localhost is a real submission. Do not unify them.
func SenderValid(fields map[string]string) bool {
	value, state := SenderAddress(fields)
	switch state {
	case SenderNone:
		return true
	case SenderOne:
		if sender.Blank(value) {
			return true
		}
		_, err := mail.ParseAddress(value)
		return err == nil
	default:
		// SenderAmbiguous today, and anything added later. The permissive
		// outcome must never be the one a new state falls into by default.
		return false
	}
}
