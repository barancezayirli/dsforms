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
