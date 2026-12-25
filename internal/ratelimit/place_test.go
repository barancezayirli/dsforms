package ratelimit

import (
	"strings"
	"testing"
)

// TestAPlaceIsOneAddressOrOneNetworkOfIPv6: whoever has a network of IPv6 has more addresses
// than anybody can count, and is one place with all of them, however each is written.
func TestAPlaceIsOneAddressOrOneNetworkOfIPv6(t *testing.T) { // ORG-AC7, ORG-AC15, E16
	t.Parallel()
	places := map[string][]string{
		"an address":     {"203.0.113.9", "::ffff:203.0.113.9", "::FFFF:cb00:7109", "0:0:0:0:0:ffff:203.0.113.9", " 203.0.113.9 ", "203.0.113.9:4711"},
		"the one beside": {"203.0.113.10", "::ffff:203.0.113.10"},
		"a network": {"2001:db8:1:2::1", "2001:db8:1:2::2", "2001:db8:1:2:ffff:ffff:ffff:ffff", "2001:0DB8:0001:0002:0000:0000:0000:0001",
			"2001:db8:1:2:8000::", "2001:db8:1:2::1%eth0", "2001:db8:1:2:0:0:203.0.113.9", "[2001:db8:1:2::1]:4711"},
		"the one after it":      {"2001:db8:1:3::1", "2001:db8:1:3::2"},
		"the one before it":     {"2001:db8:1:1:ffff:ffff:ffff:ffff"},
		"this computer":         {"127.0.0.1"},
		"this computer by IPv6": {"::1"},
		// An address that nobody can read is one place with all like it, so that nobody makes up many.
		"what is no address": {"", "unknown", "203.0.113", "203.0.113.999", "2001:db8:1:2::/64", "<b>", "\x00", strings.Repeat("a", 5000), "example.com:80"},
	}
	whose := map[string]string{}
	for what, addresses := range places {
		first := Place(addresses[0])
		if other, taken := whose[first]; taken {
			t.Errorf("E16 %s and %s are one place, %q", what, other, first)
		}
		whose[first] = what
		if len(first) > 64 {
			t.Errorf("E16 %s is kept as %d letters", what, len(first))
		}
		for _, one := range addresses[1:] {
			if got := Place(one); got != first {
				t.Errorf("E16 %s: %.60q is the place %q, and %q is %q", what, one, got, addresses[0], first)
			}
		}
	}
}
