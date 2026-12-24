package sender

import "testing"

// Every way a mail server can repeat whose an email was, and what is left of its answer.
func TestWithoutAddresses(t *testing.T) { // ORG-AC34
	t.Parallel()
	for in, want := range map[string]string{
		`550 "5.1.1 <desk+leads@people.example>: User unknown"`:       `550 "5.1.1 <[address]>: User unknown"`,
		`RFC822;DESK@PEOPLE.EXAMPLE, in desk@people.example.`:         `RFC822;[address], in [address]`,
		`to ZOË.VÀN@BÜCHER.EXAMPLE and o'brien@xn--bcher-kva.example`: `to [address] and [address]`,
		`<\"desk of vi\"@people.example> and "vi x"@[192.0.2.1]`:      `<[address]> and [address]`,
		`who knows: a@b.example, c@d.example; 250 ok`:                 `who knows: [address], [address]; 250 ok`,
		`connection refused`: `connection refused`,
	} {
		if got := WithoutAddresses(in); got != want {
			t.Errorf("of %q is left %q, want %q", in, got, want)
		}
	}
}
