package sender_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/sender"
)

// One table of what may be typed, asked of both strengths.
func TestWhatCountsAsALink(t *testing.T) {
	t.Parallel()
	for _, one := range []struct {
		typed       string
		mail, could bool
	}{
		{"https://zz.example/a", true, true},
		{"ftp://zz", true, true},
		{"www.zz", true, true},
		{"ann@zz.example", true, true},
		{"zz.example", true, true},
		{"Zz.Example now", true, true},
		{"zz。example", true, true},
		{"//zz-intranet", false, true},
		{"mailto:ann", false, true},
		{"tel:5550100", false, true},
		{"javascript:alert(1)", false, true},
		{"@zz", false, true},
		{"zz.ab1", false, true},
		{"Dr. Smith", false, false},
		{"A.B. Tools", false, false},
		{"Studio 2.5", false, false},
		{"5 p.m. or so", false, false},
		{"see: the rules", false, false},
		{"a @ sign", false, false},
	} {
		if got := sender.MailLinks(one.typed); got != one.mail {
			t.Errorf("MailLinks(%q) = %v, want %v", one.typed, got, one.mail)
		}
		if got := sender.CouldLink(one.typed); got != one.could {
			t.Errorf("CouldLink(%q) = %v, want %v", one.typed, got, one.could)
		}
		if one.mail && !one.could {
			t.Errorf("%q: the stricter one lets through what the other takes", one.typed)
		}
	}
}
