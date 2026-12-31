package hosted

import (
	"errors"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
)

// The emails of an account (planning/design/batch-2 and batch-7).

type email struct {
	subject string
	letter.Letter
}

// at is the address of a path on this service, made of the address in the settings and
// never of a request's.
func (a *Accounts) at(path string) string { return strings.TrimRight(a.BaseURL, "/") + path }

// whose says by id whom the log is to name: it has nobody's address.
func (a *Accounts) mail(to string, e email, whose ...string) error {
	if a.Mailer == nil {
		return errors.New("there is no mail server")
	}
	named := strings.Join(whose, " ")
	err := errors.New("it broke")
	a.Work.Do("the email of "+named, func() { err = a.Mailer.SendLetter(to, e.subject, e.Letter) })
	if err != nil {
		return unnamed{named + ": " + sender.WithoutAddresses(err.Error()), err}
	}
	return nil
}

// unnamed is why an email was not sent, in words without an address. What kind of thing
// went wrong can still be asked of it.
type unnamed struct {
	said string
	err  error
}

func (u unnamed) Error() string { return u.said }
func (u unnamed) Unwrap() error { return u.err }

// listed is an email to whoever runs the service about a list. lead are the words that lead in to
// it, and stand right before it; then says what is to be done or known after it. The subject is
// the title.
func listed(title, says, lead string, list []string, then string) email {
	e := written(title, title, strings.TrimSpace(says+" "+lead), "", "", then)
	e.Body = []letter.Span{{Text: strings.Join(list, "\n")}}
	return e
}

// written is an email of the service: subject, title, what it says, its button and the
// quiet lines under that.
func written(subject, title, says, button, url, after string) email {
	e := email{letter.Line(subject), letter.Letter{Brand: "Formward", Mark: true, Title: title, Intro: says, After: after,
		Foot: "Formward, a home for your website's forms."}}
	if button != "" {
		e.Button = &letter.Link{Text: button, URL: url}
	}
	return e
}

func (a *Accounts) verifyEmail(link string) email {
	e := written("Verify your email", "Verify your email",
		"Open this link to start with Formward. It works for 24 hours.", "Verify my email", a.at("/verify/"+link),
		"You did not sign up? Then do nothing, and the account goes away.")
	e.FootLink = &letter.Link{Text: "Terms", URL: a.at("/terms")}
	return withTexts(e, a.terms())
}

func (a *Accounts) accountAlready(to string) email {
	return written("You have an account already", "You have an account already",
		"Someone tried to use "+to+" for an account. You have one already, so nothing changed.", "Sign in", a.at(a.root+"/admin/login"),
		`You forgot your password? Choose "Forgot your password?" on that page. It was not you? Then do nothing.`)
}

func (a *Accounts) newPassword(to, link string) email {
	return written("Choose a new password", "Choose a new password",
		"Someone asked for a new password for "+to+". The link works for 1 hour.", "Choose a password", a.at("/reset/"+link),
		"It was not you? Then do nothing. Your password stays the same.")
}

func (a *Accounts) newAddress(to, link string) email {
	return written("Confirm your new address", "Confirm your new address",
		"You asked to sign in to Formward with "+to+". The link works for 24 hours.", "Confirm this address", a.at("/address/"+link),
		"You did not ask for this? Then do nothing, and nothing changes.")
}

// agentLetter is planning/design/batch-10/email.service.agent.
func (a *Accounts) agentLetter(agent string, may []string) email {
	e := written("An agent was let in", "An agent was let in", quoted(agent)+" can run the service from now on, as you. This is what it may do:",
		"Open your account", a.at(a.root+"/admin/account"), "It was not you? Disconnect it on your account page, and choose a new password.")
	e.Body = []letter.Span{{Text: strings.Join(may, "\n")}}
	return e
}

// quoted is the name of an organization in an email: in quotes and set apart, so that it is
// a name there whatever it says.
func quoted(name string) string { return "“" + handler.Isolate(letter.NameInASentence(name)) + "”" }

// inviteLetter asks somebody to join. Nothing anybody typed is in it but the email of who
// invites and the name of the organization, each set apart: an email from before can have a
// sign of direction in it.
func inviteLetter(by, organization string, role service.Role, url string) email {
	name, by := quoted(organization), handler.Isolate(by)
	says := saysOf[role]
	title := "invites you to " + name
	e := written(by+" "+title, title, "You join as "+says.one+". "+says.sentence+" The invite works for 7 days.", "Join "+name, url,
		"You don't know "+by+"? Then ignore this email.")
	e.By = by // the letter sets it before the title, in its own direction
	return e
}

// noticeLetter asks an address outside of an organization whether it gets its messages.
func (a *Accounts) noticeLetter(organization, to, secret string) email {
	name := quoted(organization)
	return written("New messages of "+name, "New messages of "+name,
		name+" wants to send every new message of its forms to "+to+". Open this link to say yes. It works for 7 days.",
		"See and confirm", a.at("/notify/"+secret),
		"You don't know "+name+"? Then do nothing, and no messages come.")
}

// exportReady tells whoever asked for it that the file with everything of an organization is
// there: how large it is, and the last day on which the page has it.
// The email leads to the page, which asks who opens it, and never to the file.
func (a *Accounts) exportReady(organization, id string, size int64, last time.Time) email {
	return written("Your export is ready", "Your export is ready",
		"Everything from "+quoted(organization)+" is in one file, "+handler.HumanBytes(size)+". The link works until "+
			handler.Day(last)+".", "Download", a.at(exportsPage(id)), "")
}

func (a *Accounts) addressChanged(now, before string) email {
	return written("Your address was changed", "Your address was changed",
		"You sign in with "+now+" from now on. This is the last email to "+before+".", "", "",
		"It was not you? Then write to "+a.Contact+" at once.")
}
