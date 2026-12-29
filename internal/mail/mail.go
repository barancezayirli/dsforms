package mail

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
)

// Mailer sends email over SMTP. It implements every consumer interface main.go
// wires it into — see the var _ block there, which is the list that stays
// correct.
type Mailer struct {
	Host    string
	Port    int
	User    string
	Pass    string
	From    string
	BaseURL string
	Root    string // stands before /admin in a link: empty on a self-hosted install
	Limits  Limits // left empty by the program
	// Until ends every send that is under way, and any that is begun after: the
	// program has to end. nil ends none.
	Until context.Context
}

// Limits is how long a mail server may take. One that is 0 is the program's own.
type Limits struct {
	Step    time.Duration // to connect, and for each step of the talk
	Confirm time.Duration // to answer once it has the whole email
}

// SendNotification sends the email about a new message to the form's address,
// dated when the message came in.
func (m *Mailer) SendNotification(form store.Form, sub store.Submission) error {
	return m.sendNewMessage(form, sub, "", "")
}

// SendNotificationOutside is SendNotification to an address that said yes to the messages of
// an organization and is nobody in it. ends is the whole address of the link in its foot by
// which it ends these emails.
func (m *Mailer) SendNotificationOutside(form store.Form, sub store.Submission, organization, ends string) error {
	return m.sendNewMessage(form, sub, organization, ends)
}

func (m *Mailer) sendNewMessage(form store.Form, sub store.Submission, saidYesTo, ends string) error {
	subject, l := m.newMessage(form, sub, saidYesTo)
	l.Leave, l.Ends = ends, ends != ""
	if err := m.send(form.EmailTo, subject, l, sub.CreatedAt); err != nil {
		if ends != "" {
			err = keyless{err, ends}
		}
		return fmt.Errorf("send notification: %w", err)
	}
	return nil
}

// SendLetter sends one email, styled and as plain text, to one person.
func (m *Mailer) SendLetter(to, subject string, l letter.Letter) error {
	if err := m.send(to, subject, l, time.Now()); err != nil {
		if l.Leave != "" {
			err = keyless{err, l.Leave}
		}
		return fmt.Errorf("send mail: %w", err)
	}
	return nil
}

// keyless is what a send failed with, in words that have no key of a link to leave or to end
// emails by: a mail server may quote the link, and whoever has it can use it.
type keyless struct {
	error
	link string
}

var keyedLinks = regexp.MustCompile(`/(leave|notify/end)/[^\s<>"']*`)

func (k keyless) Error() string {
	said := keyedLinks.ReplaceAllString(k.error.Error(), "/$1/...")
	if key := k.link[strings.LastIndex(k.link, "/")+1:]; key != "" {
		said = strings.ReplaceAll(said, key, "...")
	}
	return said
}

func (k keyless) Unwrap() error { return k.error }

// send puts an email together and hands it to the mail server.
func (m *Mailer) send(to, subject string, l letter.Letter, date time.Time) error {
	_, address, err := sender.ReadAddress(to)
	if err != nil {
		return fmt.Errorf("the address it goes to: %w", err)
	}
	head, from, err := senderOf(m.From, m.User)
	if err != nil {
		return fmt.Errorf("the sender: %w", err)
	}
	msg, err := compose(head, quoted(address), subject, l, date)
	if err != nil {
		return err
	}
	return m.deliver(from, quoted(address), msg)
}
