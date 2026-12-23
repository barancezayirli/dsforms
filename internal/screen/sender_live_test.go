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
		fields := map[string]string{"email": sent}
		address, ok := SenderAddress(fields)
		if address != want || ok != (want != "") {
			t.Errorf("SenderAddress(%q) = %q, %v, want %q", sent, address, ok, want)
			continue
		}
		if !ok {
			continue
		}
		rule := Rule{ID: "r1", Kind: KindBlock, Type: TypeEmail, Value: address}
		if problems := CheckRules([]Rule{rule}); len(problems) != 0 {
			t.Errorf("the rule made from %q is named as dead: %q", sent, problems[0].Reason)
		}
		if v := New(8).Decide(Input{FormID: "f", Fields: fields, Rules: []Rule{rule}, Threshold: DefaultThreshold}); !v.Matched {
			t.Errorf("the rule made from %q does not match it", sent)
		}
	}
}
