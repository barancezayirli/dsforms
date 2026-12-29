package sender_test

import (
	"testing"

	"github.com/barancezayirli/formward/internal/sender"
)

func TestWhatNamesOneBoxAndWhatIsCountedAsOne(t *testing.T) { // ACT-AC36, ACT-R17
	t.Parallel()
	for _, typed := range []string{"elif@example.com", " Elif@EXAMPLE.com\t", "elif+a+b@example.com", "Elif <elif@example.com>", "elif@example.com."} {
		if box, counted := sender.Mailbox(typed), sender.CountedBox(typed); box != "elif@example.com" || counted != box {
			t.Errorf("%q is the box %q, counted as %q", typed, box, counted)
		}
	}
	// Each of these can name one domain, or does so by another writing: one count for all.
	for _, typed := range []string{"elif@bücher.example", "elif@ｅxample.com", "elif@example。com", "elif@xn--bcher-kva.example", "elif@a.XN--bcher-kva", "Elif+2@BÜCHER.example"} {
		if got := sender.CountedBox(typed); got != "elif@(beyond ASCII)" {
			t.Errorf("ACT-R17 %q is counted as %q", typed, got)
		}
	}
	if sender.CountedBox("ada@bücher.example") == sender.CountedBox("elif@bücher.example") || sender.Mailbox("elif@bücher.example") == sender.Mailbox("elif@xn--bcher-kva.example") {
		t.Error("another before the \"@\" shares the count, or two domains are one box")
	}
	if sender.Mailbox("  ") != "" || sender.CountedBox("") != "" {
		t.Error("nothing typed is a box")
	}
}

func TestOneMailboxIsCountedOnceHoweverItIsSpelled(t *testing.T) { // ACT-AC36, ACT-R17
	t.Parallel()
	for _, typed := range []string{"victim@gmail.com", "v.i.ctim@gmail.com", "Vic.Tim@GoogleMail.com", "vic.tim+a.b@gmail.com.", "victim@googlemail.com"} {
		if box := sender.Mailbox(typed); box != "victim@gmail.com" || sender.CountedBox(typed) != box {
			t.Errorf("%q is the box %q", typed, box)
		}
	}
	if box := sender.Mailbox("vic.tim@example.com"); box != "vic.tim@example.com" {
		t.Errorf("a dot elsewhere is part of the name: %q", box)
	}
}

// TestOneMailboxAtGmailIsOne: Gmail reads no dots before the "@", and googlemail.com is gmail.com. At any
// other domain a dot can make another person.
func TestOneMailboxAtGmailIsOne(t *testing.T) { // ACT-AC36, ACT-R17
	t.Parallel()
	of := map[string]func(string) string{"box": sender.Mailbox, "count": sender.CountedBox}
	for what, box := range of {
		one := box("elifdemir@gmail.com")
		for _, typed := range []string{"elif.demir@gmail.com", "e.l.i.f.d.e.m.i.r@gmail.com", "Elif.Demir@GMail.com", "elifdemir@googlemail.com", "elif.demir@GoogleMail.com.",
			"elif.demir+list@gmail.com", "elifdemir+a.b@googlemail.com", "Elif <elif.demir@gmail.com>", `"elif.demir"@gmail.com`} {
			if got := box(typed); got != one {
				t.Errorf("ACT-AC36 the %s of %q is %q, want that of elifdemir@gmail.com, %q", what, typed, got, one)
			}
		}
		for _, two := range [][2]string{{"elif.demir@example.com", "elifdemir@example.com"}, {"elif.demir@mail.gmail.com", "elifdemir@mail.gmail.com"},
			{"elif.demir@notgmail.com", "elifdemir@notgmail.com"}, {"elifdemir@gmail.com", "elifdemir@example.com"}, {"elifdemir@gmail.com", "elif@gmail.com"}} {
			if box(two[0]) == box(two[1]) {
				t.Errorf("ACT-AC36 the %s of %q and of %q is one, want two", what, two[0], two[1])
			}
		}
	}
}

// TestDotsAreNotCountedWhereADomainMayBeGmail: one beyond ASCII can be another spelling of it, in wide letters
// say. The box itself stays exact there: two people at such a domain are two.
func TestDotsAreNotCountedWhereADomainMayBeGmail(t *testing.T) { // ACT-R17, ACT-AC36
	t.Parallel()
	for _, domain := range []string{"ｇｍａｉｌ．ｃｏｍ", "ｇｍａｉｌ.com", "gmail。com", "ＧＭＡＩＬ．ＣＯＭ", "xn--bcher-kva.example", "bücher.example"} {
		one := sender.CountedBox("elifdemir@" + domain)
		for _, typed := range []string{"elif.demir@", "el.ifdemir@", "E.lif.Demir+x.y@"} {
			if got := sender.CountedBox(typed + domain); got != one {
				t.Errorf("ACT-R17 %q is counted as %q, and without dots as %q", typed+domain, got, one)
			}
		}
		if sender.CountedBox("elif@"+domain) == one {
			t.Errorf("ACT-R17 two names at %q share a count", domain)
		}
		if sender.Mailbox("elif.demir@"+domain) == sender.Mailbox("elifdemir@"+domain) {
			t.Errorf("ACT-AC36 with a dot and without are one box at %q", domain)
		}
	}
}

// TestADotAtTheEndOfTheDomainIsNoOtherBox: such an address is not taken, or is the same as without.
func TestADotAtTheEndOfTheDomainIsNoOtherBox(t *testing.T) { // ACT-R17, ACT-AC36
	t.Parallel()
	one := sender.Mailbox("elifdemir@gmail.com")
	for _, typed := range []string{"elif.demir@gmail.com.", "elifdemir@gmail.com.", "elif.demir@GMAIL.COM. ", "<elif.demir@gmail.com.>", "elif.demir@gmail.com .", "elif.demir@gmail.com. (Elif)",
		"elif.demir@gmail.com..", "elif.demir@gmail.com. .", "elif.demir@gmail.com...", "elif.demir@googlemail.com.", "elif.demir@googlemail.com.."} {
		for _, install := range []bool{false, true} {
			to, err := sender.OneAddress(typed, install)
			if err != nil {
				continue
			}
			for _, address := range []string{typed, to} {
				if box, counted := sender.Mailbox(address), sender.CountedBox(address); box != one || counted != one {
					t.Errorf("ACT-R17 on an install %v: %q is taken, and is the box %q, counted as %q, want %q", install, address, box, counted, one)
				}
			}
		}
	}
}
