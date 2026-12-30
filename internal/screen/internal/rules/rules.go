// Package rules holds the operator's explicit overrides of the content scorer:
// addresses, domains and networks that are always accepted or always held, plus
// custom keywords that extend the built-in list.
//
// Sealed under internal/screen/internal so the matching half of the screening
// decision cannot be called, or partially reimplemented, from outside it.
package rules

import (
	"fmt"
	"log"
	"net"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/screen/internal/addr"
	"github.com/barancezayirli/formward/internal/sender"
)

// Rule kinds and types. These strings are also the CHECK constraint values on
// the filter_rules table, so changing one means a migration.
const (
	KindBlock = "block"
	KindAllow = "allow"

	TypeEmail   = "email"
	TypeDomain  = "domain"
	TypeIP      = "ip"
	TypeCIDR    = "cidr"
	TypeKeyword = "keyword"
)

// Rule is one operator-defined override.
type Rule struct {
	ID        string
	Kind      string // KindBlock | KindAllow
	Type      string // TypeEmail | TypeDomain | TypeIP | TypeCIDR | TypeKeyword
	Value     string // normalised by Validate before storage
	Note      string // free-text reminder, e.g. "restored Mar 3", "office IP"
	Hits      int
	CreatedAt time.Time
}

// Validate checks a rule value against its type and returns the normalised form
// to store. Normalising on the way in is what lets matching be a plain string
// comparison rather than a parse per submission — and it is what makes the
// UNIQUE(kind, type, value) constraint meaningful, since "Example.COM" and
// "example.com" would otherwise both be storable.
func Validate(ruleType, value string) (string, error) {
	v := strings.TrimSpace(value)
	if v == "" {
		return "", fmt.Errorf("value is required")
	}

	switch ruleType {
	case TypeEmail:
		// Through addr.Canonical, which is also what every submission value is
		// reduced by. Storing a rule in a form matching cannot produce is a rule
		// that never fires, and that gap was a live bypass twice.
		addr, ok := addr.Canonical(v)
		if !ok {
			return "", fmt.Errorf("not a valid email address: %s", v)
		}
		return addr, nil

	case TypeDomain:
		// sender.ASCIILower, not strings.ToLower, for the same reason as addresses: the
		// domain half of a submission address is folded the same way, so folding
		// the rule differently would let a Unicode spelling match it.
		d := sender.ASCIILower(strings.TrimPrefix(strings.TrimPrefix(v, "@"), "."))
		d = strings.TrimPrefix(sender.WithoutDot("@"+d), "@")
		if !isHostname(d) {
			return "", fmt.Errorf("not a valid domain: %s", v)
		}
		return d, nil

	case TypeIP:
		ip := net.ParseIP(v)
		if ip == nil {
			return "", fmt.Errorf("not a valid IP address: %s", v)
		}
		// String() normalises: 2001:0DB8::0001 and 2001:db8::1 are one address
		// and must not be storable as two rules.
		return ip.String(), nil

	case TypeCIDR:
		_, network, err := net.ParseCIDR(v)
		if err != nil {
			return "", fmt.Errorf("not a valid CIDR range: %s", v)
		}
		// ParseCIDR masks host bits off, so 45.155.204.7/24 normalises to
		// 45.155.204.0/24 — the range the operator actually asked for.
		return network.String(), nil

	case TypeKeyword:
		k := strings.ToLower(v)
		if len(k) < 2 {
			return "", fmt.Errorf("keyword is too short to be meaningful: %q", v)
		}
		return k, nil
	}

	return "", fmt.Errorf("unknown rule type: %s", ruleType)
}

// isHostname reports whether s looks like a dotted hostname. Deliberately
// strict: a value with a scheme, a path, a space or no dot is far more likely
// to be a mistake than a domain the operator meant.
func isHostname(s string) bool {
	if len(s) > 253 || !strings.Contains(s, ".") {
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if label == "" || len(label) > 63 {
			return false
		}
		for i, r := range label {
			switch {
			case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			case r == '-' && i != 0 && i != len(label)-1:
			default:
				return false
			}
		}
	}
	return true
}

// Match reports the first rule that applies to a submission, allow rules first.
//
// Allow wins over block by construction rather than by ordering luck: an
// operator who allowlists an address after a false positive must not have it
// held again by a broader block rule they set up months earlier and forgot.
//
// Keyword rules are never matched here. They feed the scorer at the usual
// keyword weight instead, preserving the rule that a single keyword hit never
// holds a submission on its own.
func Match(rules []Rule, data map[string]string, ip string) (Rule, bool) {
	return MatchFrom(rules, data, "", nil, ip)
}

// MatchFrom is Match, where at is the field that addr.SenderAt takes for the sender's, and apart
// are values that a block rule sees besides: those of a field that holds several, each by itself.
func MatchFrom(rules []Rule, data map[string]string, at string, apart []string, ip string) (Rule, bool) {
	// Which addresses a rule may consider depends on its kind: an allow rule sees
	// only the sender field, a block rule sees every field. See senderAddresses.
	senderOnly := &values{all: senderValues(data, at)}
	anyField := &values{all: append(allValues(data), apart...)}

	for _, kind := range []string{KindAllow, KindBlock} {
		seen := anyField
		if kind == KindAllow {
			seen = senderOnly
		}
		for _, r := range rules {
			if r.Kind != kind || r.Type == TypeKeyword {
				continue
			}
			if matches(r, seen, ip) {
				return r, true
			}
		}
	}
	return Rule{}, false
}

// values are what a rule looks through. Each is read once for all the rules, and only where a
// rule asks: a message can have thousands.
type values struct {
	all     []string
	emails  map[string]bool // the addresses, as they are compared
	domains map[string]bool // the hosts of the addresses
}

func (v *values) hasEmail(address string) bool {
	if v.emails == nil {
		v.emails = map[string]bool{}
		for _, one := range v.all {
			if a, ok := addr.Canonical(one); ok {
				v.emails[a] = true
			}
		}
	}
	return v.emails[address]
}

func (v *values) hasDomain(domain string) bool {
	if v.domains == nil {
		v.domains = map[string]bool{}
		for _, one := range v.all {
			for _, host := range addr.Hosts(one) {
				v.domains[host] = true
			}
		}
	}
	for host := range v.domains {
		if addr.Below(host, domain) {
			return true
		}
	}
	return false
}

// matches says whether a rule applies to a message with these field values and
// this address of a client.
func matches(r Rule, seen *values, ip string) bool {
	switch r.Type {
	case TypeEmail:
		return seen.hasEmail(addr.Dotless(r.Value))

	case TypeDomain:
		return seen.hasDomain(r.Value)

	case TypeIP:
		if ip == "" {
			return false
		}
		parsed := net.ParseIP(ip)
		return parsed != nil && parsed.String() == r.Value
	case TypeCIDR:
		if ip == "" {
			return false
		}
		parsed := net.ParseIP(ip)
		if parsed == nil {
			return false
		}
		_, network, err := net.ParseCIDR(r.Value)
		return err == nil && network.Contains(parsed)
	}

	// Keyword rules feed the scorer instead: Match filters them out before this.
	// Unreachable for any other type while the filter_rules CHECK constraint holds. It is called out
	// rather than left as a bare fallthrough because returning false here is
	// fail-open for a *block* rule: a rule the operator believes is protecting
	// them would silently match nothing.
	//
	// Every case above returns explicitly so that only a genuinely unknown type
	// arrives here. The email and domain cases used to fall out of their loops on
	// an ordinary non-match, so this fired once per rule per submission and
	// buried the one event it exists to make loud. Pinned by
	// TestMatchLogsOnlyForAGenuinelyUnknownType.
	log.Printf("screen: rule %s has unknown type %q; matched nothing", r.ID, r.Type)
	return false
}

// allValues are every field's value.
//
// Used for *block* rules only. Looking at all fields rather than one named
// "email" is right there: forms in the wild call it contact_address, reply_to,
// your-email and worse, and a spammer will not helpfully put their address in
// the field we happen to check.
func allValues(data map[string]string) []string {
	out := make([]string, 0, len(data))
	for _, v := range data {
		out = append(out, v)
	}
	return out
}

// senderValues is the sender's field for *allow* rule matching, or nothing when
// the sender is absent or ambiguous. It is the field "email", or where there is
// none the field at, which fields.Rules.Address found.
//
// The asymmetry with allValues is the whole point. Submitters choose their own
// field names, so scanning every field for an allow rule turns any mention of an
// allowlisted address into a skeleton key: appending one junk field bypasses the
// block list and all content scoring at once. The allowlisted address is usually
// the operator's own or a known customer's — guessable, not secret.
func senderValues(data map[string]string, at string) []string {
	raw, state := addr.SenderAt(data, at)
	if state != addr.SenderOne {
		return nil
	}
	return []string{raw}
}

// Keywords returns the custom blocking keywords, for the scorer to add to its
// built-in list. Allow-kind keywords are meaningless and ignored.
func Keywords(rules []Rule) []string {
	var out []string
	for _, r := range rules {
		if r.Kind != KindBlock || r.Type != TypeKeyword {
			continue
		}
		// Blanks are dropped here, at the boundary where operator data enters
		// the scoring path, and not only in the scorer that consumes them.
		//
		// The scorer does filter them, so this was not a live bug — but the
		// defence against "every string contains the empty string" sat two
		// packages away from where a blank can enter, which makes it one edit
		// from being a bug. A blank keyword reaching strings.Contains scores
		// every submission on every field.
		if strings.TrimSpace(r.Value) == "" {
			continue
		}
		out = append(out, r.Value)
	}
	return out
}
