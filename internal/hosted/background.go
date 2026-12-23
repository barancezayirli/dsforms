package hosted

import (
	"context"
	"time"

	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/underway"
)

// Emails sends what an organization tells about its messages and sign-ups.
type Emails interface {
	handler.Notifier
	handler.ConfirmationMailer
}

// Nightly is something that is done of every organization once a night.
type Nightly struct {
	Name string // what the log calls it when it fails
	Do   func(context.Context, *orgs.Org) error
}

// BackgroundOptions is what a Background is made of.
type BackgroundOptions struct {
	Main *service.Main
	Orgs *orgs.Orgs
	Work *underway.Work   // of the whole service
	Now  func() time.Time // nil is time.Now

	// Emails is what sends the emails of an organization, and gives nil where no mail
	// server is set.
	Emails  func(organization string) Emails
	Webhook handler.WebhookSender

	// Nightly is what the round does of each organization beside its own.
	Nightly []Nightly
	// AtOnce is how many emails to waitlists are under way at one moment, of all
	// organizations together. 0 is the usual number.
	AtOnce int
}

// Background is what the service does when nobody asks: the round of every night, what
// waited and has room now, and the emails to waitlists of organizations nobody opens.
type Background struct{}

// NewBackground begins nothing yet.
func NewBackground(BackgroundOptions) *Background { panic("todo") }

// Start has all of it done at its time, until a stop begins.
func (b *Background) Start() { panic("todo") }

// Round does the work of a night, of one organization after another. It returns when that is
// done, or as soon as ctx or the service ends.
func (b *Background) Round(context.Context) { panic("todo") }

// LookAtChanges lets in what waits in the organizations that may do more, or less, since
// they were last looked at.
func (b *Background) LookAtChanges(context.Context) { panic("todo") }

// SendMail opens the organizations that have an email to a waitlist to send by now. What
// StartSender began in each sends it.
func (b *Background) SendMail(context.Context) { panic("todo") }

// StartSender starts w as the one sender of the emails to waitlists of an organization that
// was just opened: it takes turns with those of the others, and what the main database noted
// of it goes once it has nothing left to send.
func (b *Background) StartSender(o *orgs.Org, w *broadcaster.Worker) { panic("todo") }

// Queue has queue put an email to a waitlist into an organization's database, once the main
// database has noted that this organization has one to send, and wakes its sender where it is
// open. Without the note nothing is put there. The error is why it is not queued.
func (b *Background) Queue(organization string, queue func() error) error { panic("todo") }
