package hosted

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/service"
)

// TestTheInviteNamesWhoInvitesOnce: the title begins with the inviter, whom the letter
// sets in a place of their own, and the subject names them too.
func TestTheInviteNamesWhoInvitesOnce(t *testing.T) { // ORG-AC10
	t.Parallel()
	e := inviteLetter("ada@people.example", "Acme", service.Member, "http://forms.example/invite/x")
	text, _, err := letter.Render(e.Letter)
	if err != nil {
		t.Fatal(err)
	}
	title := strings.Split(text, "\n\n")[1]
	for what, got := range map[string]string{"the title": title, "the subject": e.subject} {
		if !strings.HasPrefix(plainly(got), "ada@people.example invites you to ") || strings.Count(got, "ada@people.example") != 1 {
			t.Errorf("%s is %q, and names who invites once, at its start", what, got)
		}
	}
}

// TestEveryEmailInALetterIsSetApart, in its subject, its plain text and its page: it can be one
// that was kept when an email could have a sign of direction in it. That is asked of every
// letter of an account.
func TestEveryEmailInALetterIsSetApart(t *testing.T) { // I1, ORG-AC11
	t.Parallel()
	a := &Accounts{}
	a.BaseURL = "http://forms.example"
	const one, other = "ada@people.example", "ada2@people.example"
	for what, e := range map[string]email{
		"an invite":           inviteLetter(one, "Acme", service.Member, a.at("/invite/x")),
		"there is an account": a.accountAlready(one),
		"a new password":      a.newPassword(one, "x"),
		"another address":     a.newAddress(one, "x"),
		"told the old one":    a.addressChanged(one, other),
	} {
		text, page, err := letter.Render(e.Letter)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(text, one) {
			t.Errorf("%s names nobody: this test looks past it", what)
		}
		for where, said := range map[string]string{"subject": e.subject, "text": text, "page": page} {
			for _, loose := range notApart(said) {
				t.Errorf("I1 %s, in its %s, has an email that is not set apart: %q", what, where, loose)
			}
		}
	}
}

// what a role may do, as an invite says it.
var canAs = map[service.Role]string{
	service.Member: "You can read and mark its messages.",
	service.Admin:  "You can change its forms, waitlists, people and settings.",
	service.Owner:  "You can do everything, the plan too.",
}

// TestAnInviteSaysWhatOneCanDo, on its page and in its letter, and gives nobody an order.
func TestAnInviteSaysWhatOneCanDo(t *testing.T) { // L6, ORG-AC11
	t.Parallel()
	x := newTabs(t)
	for role := range canAs {
		text, _, err := letter.Render(inviteLetter("ada@people.example", "Acme", role, "http://forms.example/invite/x").Letter)
		if err != nil {
			t.Fatal(err)
		}
		x.jar = map[string]string{}
		x.as(x.ada)
		link := x.invited(string(role)+"@people.example", role)
		x.jar = map[string]string{}
		for where, words := range map[string]string{"the letter": text, "the page": x.sees(link)} {
			words = strings.Join(strings.Fields(plainly(words)), " ")
			for other, can := range canAs {
				if strings.Contains(words, can) != (other == role) {
					t.Errorf("L6 to %s %s says %q: %v", role, where, can, other != role)
				}
			}
			if strings.Contains(words, saysOf[role].can+".") {
				t.Errorf("L6 to %s %s says %q still", role, where, saysOf[role].can)
			}
			if !strings.Contains(words, saysOf[role].one) {
				t.Errorf("L6 to %s %s does not say %q", role, where, saysOf[role].one)
			}
		}
	}
}
