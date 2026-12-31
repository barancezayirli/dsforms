package mail

import (
	"cmp"
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
)

// How much of a message its email holds; the rest is read in the admin.
const fieldsShown, textShown = 10, 1000

// restInFormward is said to whoever can't open it.
const restInFormward = "The rest is in Formward."

// newMessage is the email about a submission. saidYesTo is "" for whoever the form's pages
// are open to, and otherwise the organization, as a sentence names it, to whose messages
// somebody said yes who is nobody there: their email leads to no page.
func (m *Mailer) newMessage(form store.Form, sub store.Submission, saidYesTo string) (subject string, l letter.Letter) {
	base := strings.TrimRight(m.BaseURL, "/")
	at := base + m.Root + "/admin/forms/" + form.ID
	l = letter.Letter{
		Brand:  "Formward",
		Mark:   true,
		Title:  "A new message in " + letter.Apart(form.Name),
		Quoted: true,
		Button: &letter.Link{Text: "Read and answer", URL: at + "/submissions/" + sub.ID},
		Foot:   "You get this because you asked for an email for each new message in " + letter.Apart(form.Name) + ".",

		FootLink: &letter.Link{Text: "Change it", URL: at + "/edit"},
	}

	// The runner of the steps says where the address is. Who sends without it, as a test does,
	// has a message of a form that nothing is known of.
	emailKey := sub.AddressField
	if emailKey == "" {
		emailKey, _ = fields.Rules{Any: true}.Address(sub.Data)
	}
	facts, text := sender.Split(sub.Data)
	nameKey, named := sender.NameField(sub.Data)
	if named && text != "" {
		// The name as every list has it. One that was cut stays whole among the
		// fields.
		who := sender.Writer{Data: sub.Data, At: emailKey}.Label()
		l.By, l.Title, l.Intro = who, "wrote to you", "in "+letter.Apart(form.Name)
		if who == strings.Join(strings.Fields(sub.Data[nameKey]), " ") {
			facts = slices.DeleteFunc(facts, func(f sender.Field) bool { return f.Key == nameKey })
		}
	}

	// Name, email, then A to Z.
	rank := func(f sender.Field) int {
		switch {
		case named && f.Key == nameKey:
			return 0
		case emailKey != "" && f.Key == emailKey:
			return 1
		default:
			return 2
		}
	}
	slices.SortStableFunc(facts, func(a, b sender.Field) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(strings.ToLower(a.Key), strings.ToLower(b.Key)))
	})

	if more := len(facts) - fieldsShown; more > 0 {
		rest := " Open the message to see all of them."
		if saidYesTo != "" {
			rest = " " + restInFormward
		}
		l.MoreFacts = sender.MoreFields(more) + rest
		facts = facts[:fieldsShown]
	}
	for _, f := range facts {
		l.Facts = append(l.Facts, letter.Fact{Name: f.Key, Value: f.Value})
	}
	if start, cut := sender.Excerpt(text, textShown); cut {
		l.Body = []letter.Span{{Text: start + "…"}}
		rest := "Open it to read all of it."
		if saidYesTo != "" {
			rest = restInFormward
		}
		l.MoreBody = "The message goes on. " + rest
	} else if text != "" {
		l.Body = []letter.Span{{Text: start}}
	}

	l.After = "Received on " + sub.CreatedAt.UTC().Format("Jan 2, 2006 at 15:04 UTC")
	if sub.IP != "" {
		l.After += " from " + sub.IP
	}
	l.After += "."
	if saidYesTo != "" {
		l.Button, l.FootLink = nil, nil
		l.Foot = "You get this because you said yes to the messages of " + saidYesTo + "."
	}
	return "[Formward] New submission: " + letter.Apart(form.Name), l
}
