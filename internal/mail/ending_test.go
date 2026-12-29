package mail_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
)

// The link by which an address outside of an organization ends the emails about its messages, in the
// foot of each (T45 of phase 4; ACT-AC47, ACT-R22, design E41).

const endsThem = "https://forms.example.com/notify/end/0a1b2c3d4e5f60718293a4b5c6d7e8f9"

// endsIn fails unless the only link of an email is this one, in the foot of both versions and
// after all else, and its head has none of the lines of a list: it tells of one message.
func endsIn(t *testing.T, e postbox.Email, link string) {
	t.Helper()
	if links := e.Page.Links(); !slices.Equal(links, []string{link}) {
		t.Errorf("ACT-AC47 the email leads to %q, want only %q", links, link)
	}
	if !strings.HasSuffix(strings.TrimSpace(e.Text), "\nEnd these emails: "+link) {
		t.Errorf("ACT-AC47 the plain version does not end with the link:\n%.900s", e.Text)
	}
	if styled := strings.TrimSpace(e.Page.Text()); !strings.HasSuffix(styled, "End these emails") {
		t.Errorf("ACT-AC47 the styled version does not end with the link:\n%.900s", styled)
	}
	for name := range e.Header {
		if strings.HasPrefix(name, "List-") {
			t.Errorf("ACT-R22 the head has %s, and the email is no list", name)
		}
	}
	e.NeverSays(t, "Leave the list")
}

// toSales are the two ways to send the email about a message to an address outside.
var toSales = map[string]func(m *mail.Mailer, ends string) error{
	"by itself": func(m *mail.Mailer, ends string) error {
		return m.SendNotificationOutside(ofContact, ada, "“Acme”", ends)
	},
	"with an end": func(m *mail.Mailer, ends string) error {
		return m.SendingOutside(context.Background())(ofContact, ada, "“Acme”", ends)
	},
}

var ofContact = store.Form{ID: "f1", Name: "Contact", EmailTo: "sales@lind.example"}

func TestAnEmailToAnAddressOutsideHasTheLinkThatEndsThem(t *testing.T) { // ACT-AC47, ACT-R22, E41
	t.Parallel()
	for how, sends := range toSales {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			m, box := mailer(t)
			if err := sends(m, endsThem); err != nil {
				t.Fatal(err)
			}
			e := box.Only(t)
			e.Says(t, "You get this because you said yes to the messages of “Acme”.", "End these emails")
			endsIn(t, e, endsThem)
		})
	}
	// Whoever has the form's pages open to them has the link of before, and no other.
	e := about(t, map[string]string{"message": "Hello"})
	e.Says(t, "Change it")
	e.NeverSays(t, "End these emails", "/notify/")
}

// TestAnEmailThatFailsHasNoKeyInItsReason: a mail server may quote the link, and whoever reads why
// could end the emails with it. Whether the email may have arrived is known all the same.
func TestAnEmailThatFailsHasNoKeyInItsReason(t *testing.T) { // ACT-R22
	t.Parallel()
	key := endsThem[strings.LastIndex(endsThem, "/")+1:]
	for how, sends := range toSales {
		for what, quotes := range map[string]string{"the link": "refused, for it leads to " + endsThem, "the key": "refused <" + key + ">", "the link in capitals of the site": "refused HTTPS://FORMS.EXAMPLE.COM/notify/end/" + key + "."} {
			for code, is := range map[string]steps.Is{"550 ": steps.Refused, "451 ": steps.Failed} {
				m, _ := mailer(t, &postbox.Box{Answer: func(postbox.Mail) string { return code + quotes }})
				err := sends(m, endsThem)
				if err == nil || !strings.Contains(err.Error(), "refused") || steps.Result(err).Is != is {
					t.Errorf("ACT-R22 %s, refused with %s%s, the reason is %v", how, code, what, err)
				}
				if err != nil && (strings.Contains(err.Error(), key) || strings.Contains(steps.Result(err).Said, key)) {
					t.Errorf("ACT-R22 %s, with %s in the answer the reason has the key of the link: %v", how, what, err)
				}
			}
		}
	}
}
