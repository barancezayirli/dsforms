package screen

import "testing"

// A rule made from a sender is never named as one that can never match, and it
// matches the message it was made from. Where no such rule can be made, the
// sender has no address for one.
func TestARuleMadeFromASenderIsNeverNamedAsDead(t *testing.T) { // T11's M1
	t.Parallel()
	for sent, want := range map[string]string{
		`"a,b"@example.com`:       "a,b@example.com",
		`"a\"b"@example.com`:      `a"b@example.com`,
		`"(a)"@example.com`:       "(a)@example.com",
		`Ada <"a;b"@Example.COM>`: "a;b@example.com",
		"ada@example.com":         "ada@example.com",
		"@example.com":            "",
		"ada@.com":                "",
	} {
		for _, at := range []string{"email", "Work email"} { // the second as fields.Rules.Address finds it
			fields := map[string]string{at: sent}
			address, ok := SenderAddressAt(fields, at)
			if address != want || ok != (want != "") {
				t.Errorf("SenderAddressAt(%q, %q) = %q, %v, want %q", sent, at, address, ok, want)
				continue
			}
			if !ok {
				continue
			}
			for _, kind := range []string{KindBlock, KindAllow} {
				rule := Rule{ID: "r1", Kind: kind, Type: TypeEmail, Value: address}
				if problems := CheckRules([]Rule{rule}); len(problems) != 0 {
					t.Errorf("the %s rule made from %q is named as dead: %q", kind, sent, problems[0].Reason)
				}
				if v := New(8).Decide(Input{FormID: "f", Fields: fields, Sender: at, Rules: []Rule{rule}, Threshold: DefaultThreshold}); !v.Matched {
					t.Errorf("the %s rule made from %q in %q does not match it", kind, sent, at)
				}
			}
		}
	}
}
