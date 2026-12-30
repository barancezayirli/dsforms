package main

import (
	"testing"

	"github.com/barancezayirli/formward/internal/screen"
)

// TestABlockedAddressInAnyBoxHoldsAMessage: what is joined reads as no address, so a rule looks at each
// value too. Of an address field the later values do nothing.
func TestABlockedAddressInAnyBoxHoldsAMessage(t *testing.T) { // TAG-R14, E24
	t.Parallel()
	r, s, _ := public(t, nil)
	for _, rule := range [][2]string{{screen.TypeEmail, "eve@blocked.example"}, {screen.TypeDomain, "bad.example"}} {
		if _, err := s.AddFilterRule(screen.KindBlock, rule[0], rule[1], ""); err != nil {
			t.Fatal(err)
		}
	}
	n := 0
	for _, w := range eachWay {
		for _, tt := range []struct {
			what string
			sent []entry
			held bool
		}{
			{"the address in the second box", boxes("contact", "ada@example.org", "eve@blocked.example"), true},
			{"one of the domain in the first", boxes("contact", "zed@bad.example", "ada@example.org"), true},
			{"neither", boxes("contact", "ada@example.org", "kenji@example.org"), false},
			{"behind the address of the sender", boxes("email", "ada@example.org", "eve@blocked.example"), false},
		} {
			n++
			where := "TAG-R14 " + tt.what + ", sent " + w.how
			isTaken(t, where, w.sentBy(t, r, n, "/f/f1", append(tt.sent, text("message", "hello"))...))
			if left, has := lastOf(t, s, "/f/f1"); has != n || left.held != tt.held {
				t.Errorf("%s: %d are stored, want %d, the last held: %v, want %v", where, has, n, left.held, tt.held)
			}
		}
	}
}
