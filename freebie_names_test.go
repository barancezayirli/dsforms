package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// TestANameStandsAlikeInEveryEmailToAStranger: in the subject and both versions of the freebie's email, of
// the confirmation of a sign-up and of an email to everyone on a waitlist. The long table of names is in
// internal/letter/fill_test.go; these show that every email asks the same rule.
func TestANameStandsAlikeInEveryEmailToAStranger(t *testing.T) { // ACT-AC37, E31
	t.Parallel()
	g := newGiving(t)
	g.gives(store.Freebie{Name: "list.pdf", Subject: "For {{name}}: your list", Text: "Hi {{name}}, here it is."}, priceList)
	l := lettersAt(t, site, 0)
	if _, err := l.s.DB().Exec("UPDATE waitlists SET confirm_subject = 'For {{name}}: your place', confirm_body = 'Hi {{name}}, here it is.'"); err != nil {
		t.Fatal(err)
	}
	names := []struct{ typed, reads string }{
		{"Elif Demir", "Elif Demir"}, {"Dr.Who", "Dr. Who"}, {"O'Brien", "O'Brien"}, {"Ayşe-Nur Yılmaz", "Ayşe-Nur Yılmaz"}, {"🌻", "🌻"},
		{strings.Repeat("ğ", 60), strings.Repeat("ğ", 60)}, {"Class of 2027", "Class of 2027"}, {"<b>Dora", "<b>Dora"}, {"  Ada   Lovelace ", "Ada Lovelace"}, {"\u202eAda\u200b", "Ada"},
		{"", ""}, {"   ", ""}, {"\u200b\u2060", ""},
		{strings.Repeat("ğ", 61), ""}, {strings.Repeat("Ada Maria ", 8) + "Lovelace", ""}, // 88: it stood there until now
		{"Ada\nLovelace", ""}, {"Ada\r\nBcc: eve@evil.example", ""}, {"Ada / Bob", ""}, {"www.evil", ""}, {"ada@evil", ""}, {"evil.example", ""}, {"https://evil.example", ""},
		{"evil\u3002example", ""}, {"evil\uff0eexample", ""}, {"ev\u200bil.exa\u00admple", ""}, {"evil\uff0fexample", ""}, {"You won, call 0800 123 456", ""}, {"Ada \u0661\u0662\u0663\u0664\u0665", ""},
	}
	address := func(n int) string { return fmt.Sprintf("someone%d@example.com", n) }
	for n, name := range names {
		g.asks(name.typed, address(n))
		if a := l.signsUp(n, address(n), name.typed); a.status != 200 {
			t.Fatalf("the sign-up of %q is answered %d", name.typed, a.status)
		}
	}
	l.settled()
	if _, err := l.s.BroadcastToWaitlist(store.Broadcast{ID: "all", WaitlistID: "w1", Subject: "For {{name}}: the news", Body: "Hi {{name}}, here it is."}, nil); err != nil {
		t.Fatal(err)
	}
	l.worker(1).RunOnce()
	for n, name := range names {
		all := map[string][]postbox.Email{
			"the freebie":              gotBy(t, g.box, "ACT-AC37", address(n), 1),
			"the confirmation and all": gotBy(t, l.box, "ACT-AC37", address(n), 2),
		}
		for which, emails := range all {
			for _, e := range emails {
				greets, called := "Hi, here it is.", "For: "
				if name.reads != "" {
					greets, called = "Hi "+name.reads+", here it is.", "For "+name.reads+": "
				}
				if !strings.HasPrefix(e.Subject, called) {
					t.Errorf("ACT-AC37 %s to %q is called %q, want %q", which, name.typed, e.Subject, called+"…")
				}
				e.Says(t, greets)
				if name.reads == "" {
					// Each with a sign that no key of a freebie has: a key is random letters, and now and then has "Bcc".
					e.NeverSays(t, "Bcc:", "@evil", "www.evil", "evil.", "evil/e", "evil example", "evil\u3002", "evil\uff0e", "evil\uff0f", "0800 123", "Lovelace", "ğğğ")
				}
			}
		}
	}
}

// TestTheAddressStandsAlikeInEveryEmailToAStranger: without a "+" and what follows it, in the subject and both
// versions. Each goes to the address as it was typed. TestTheAddressInTheEmailSaysNothingMore has more of the
// freebie's.
func TestTheAddressStandsAlikeInEveryEmailToAStranger(t *testing.T) { // ACT-AC37, E31
	t.Parallel()
	l := lettersAt(t, site, 0)
	const text = "It went to {{email}}. Write to ada+help@boxworks.example."
	if _, err := l.s.DB().Exec("UPDATE waitlists SET confirm_subject = 'You are in, {{email}}', confirm_body = ?", text); err != nil {
		t.Fatal(err)
	}
	people := map[string]string{
		"elif@example.com": "elif@example.com", "ada.l+list@example.com": "ada.l@example.com", "marc+zz-one+zz-two@example.com": "marc@example.com", "priya+www.zz-prize.example@example.com": "priya@example.com",
	}
	n := 0
	for typed := range people {
		if a := l.signsUp(n, typed, "Somebody"); a.status != 200 {
			t.Fatalf("the sign-up of %q is answered %d", typed, a.status)
		}
		n++
	}
	l.settled()
	if _, err := l.s.BroadcastToWaitlist(store.Broadcast{ID: "all", WaitlistID: "w1", Subject: "News for {{email}}", Body: text}, nil); err != nil {
		t.Fatal(err)
	}
	l.worker(1).RunOnce()
	for typed, shown := range people {
		emails := gotBy(t, l.box, "ACT-AC34 as typed,", typed, 2)
		for i, subject := range []string{"You are in, " + shown, "News for " + shown} {
			if emails[i].Subject != subject {
				t.Errorf("ACT-AC37 an email to %q is called %q, want %q", typed, emails[i].Subject, subject)
			}
			emails[i].Says(t, "It went to "+shown+". Write to ada+help@boxworks.example.")
			emails[i].NeverSays(t, "zz-", "+list")
		}
	}
}
