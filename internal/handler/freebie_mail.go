package handler

import (
	"context"
	"errors"
	"strings"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/sender"
	runs "github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
)

// The email that gives what a form gives (design/phase-4-after-a-submit.md E29 to E33). Its run is
// claimed as that of every step; what it says is put together here, as it is when it goes.

// FreebieData is what the email of a freebie is made of.
type FreebieData interface {
	GiftMail(submissionID string) (store.Gift, store.Freebie, error)
	EmailKey(submissionID string) (string, error)
}

// FreebieGate is a mailer of a plan. MayGive is nil where the plan has the freebie, and then brand
// is whose name stands at the top of the email; else it is as a send that is not to be.
type FreebieGate interface {
	MayGive() (brand string, err error)
}

// SendsFreebies has a runner send the email of a freebie by mail, whose links are of the site at
// site. Without a mailer the runner has nobody for it, as where there is no mail server.
func SendsFreebies(r *runs.Runner, mail ConfirmationMailer, data FreebieData, site string, hosted bool) {
	if !isNil(mail) {
		r.Do[string(store.StepFreebie)] = freebieDoer{mail, data, site, hosted}
	}
}

// FewADay is mail that an address somebody typed gets no more of in a day than count has room for:
// the confirmations of sign-ups and the emails of a freebie together. One that was surely not handed
// over is given back. It is the limit of an install; a plan's mailer has its own.
func FewADay(mail ConfirmationMailer, count *ratelimit.Daily) ConfirmationMailer {
	if isNil(mail) {
		return mail
	}
	return fewADay{mail, count}
}

type fewADay struct {
	mail  ConfirmationMailer
	count *ratelimit.Daily
}

func (f fewADay) SendLetter(to, subject string, l letter.Letter) error {
	back, ok := f.count.Try(sender.CountedBox(to))
	if !ok {
		return OutOfDay
	}
	err := f.mail.SendLetter(to, subject, l)
	if err != nil && !Unsure(err) {
		back()
	}
	return err
}

// OutOfDay is why an email is left out once its address has had those of the day.
var OutOfDay = LeftOut{Reason: store.WhyDay, Said: "The address has had its emails of today"}

type freebieDoer struct {
	mail   ConfirmationMailer
	data   FreebieData
	site   string
	hosted bool
}

func (d freebieDoer) Do(_ context.Context, _ store.Run, m runs.Message) runs.Outcome {
	brand := m.Form.Name
	if gate, is := d.mail.(FreebieGate); is {
		name, err := gate.MayGive()
		if err != nil {
			return sent(err, m)
		}
		brand = name
	}
	gift, freebie, err := d.data.GiftMail(m.ID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return runs.Outcome{Is: runs.LeftOut, Why: store.WhyGone, Said: "It is no longer given"}
	case err != nil:
		return runs.Outcome{Is: runs.NotYet, Said: "It could not be read", Err: err}
	}
	// What a stranger typed stands in the head of the email only where it is one address.
	to, err := sender.OneAddress(gift.Email, !d.hosted)
	if err != nil {
		return runs.Outcome{Is: runs.LeftOut, Why: store.WhyNoAddress, Said: "No address"}
	}
	key, err := d.data.EmailKey(m.ID)
	if err != nil {
		return runs.Outcome{Is: runs.NotYet, Said: "It could not be read", Err: err}
	}
	button := "Download " + freebie.Name
	if freebie.Link != "" {
		button = strings.TrimSpace("Open " + freebie.Name)
	}
	subject, l := letter.ForFreebie(brand, m.Form.Name, freebie.Subject, freebie.Text,
		letter.Link{Text: button, URL: letter.GiftAt(d.site, m.Form.ID, key)},
		letter.Person{Name: gift.Name, Email: to})
	return sent(d.mail.SendLetter(to, subject, l), m)
}
