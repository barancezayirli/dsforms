package sender_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/sender"
)

// T10-F3: "<...>" at the end holds the address, and a text that ends with a ">" and
// has not one address there is refused with a reason.
func TestReadAddressWithABracketAtTheEnd(t *testing.T) {
	t.Parallel()
	for typed, want := range map[string]string{
		`Ops, too <ops@b.example>`:       "ops@b.example",
		`Ops, too <"a>b"@b.example>`:     "a>b@b.example",
		`ada@b.example, <ops@b.example>`: "ops@b.example",
		`ops@b.example>`:                 "",
		`>`:                              "",
		`Ops, too <ops>`:                 "",
		`Ops <too> <ops@b.example>`:      "",
		`<a@b.example>, <ops@b.example>`: "",
	} {
		_, address, err := sender.ReadAddress(typed)
		if address != want || (err == nil) != (want != "") {
			t.Errorf("T10-F3 %q is read as %q (%v), want %q", typed, address, err, want)
		}
	}
}
