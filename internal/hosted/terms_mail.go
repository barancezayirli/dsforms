package hosted

// The emails that go to many, each once: new terms and another text about privacy to everybody
// with an account, a company that newly helps to run the service and a text of whoever runs it
// to owners. internal/service keeps who is left; the program that runs sends them, one after
// another and beside all else it does, since thousands take hours.

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/date"
	"github.com/barancezayirli/formward/internal/legal"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

const (
	day = 24 * time.Hour
	// Somebody is told of new terms or another text this long before its day at the most, as
	// the terms say, and legal.NoticeDays before at the least.
	toldAhead = 60 * day
	notice    = legal.NoticeDays * day
)

// holdsFrom is the day from which something holds for somebody who was told at told: its own
// day, and never less than the notice after the email, in whole days.
func holdsFrom(from, told time.Time) time.Time {
	soonest := told.UTC().Add(notice + day - time.Nanosecond).Truncate(day)
	if soonest.After(from) {
		return soonest
	}
	return from
}

// noteAnnouncements notes what the program is started with that is new to somebody.
func (b *Background) noteAnnouncements() error {
	main, now := b.o.Main, b.now()
	due := func(p legal.Page) bool { return !p.From.After(now.Add(toldAhead)) }
	var failed []error
	// The terms stand first, and the text about privacy after them.
	if len(b.o.Texts) > 1 {
		terms, privacy := b.o.Texts[0], b.o.Texts[1]
		failed = append(failed, main.NoteTerms(terms.Version, due(terms)),
			main.NotePrivacy(service.Seen{Name: privacy.Version, Text: "It holds from " + date.WithYear(privacy.From) + ". In short: " + privacy.Changed}, due(privacy)))
	}
	if b.o.Helpers != nil {
		helpers := make([]service.Seen, len(b.o.Helpers))
		for i, one := range b.o.Helpers {
			helpers[i] = service.Seen{Name: one.Name, Text: one.Name + " (" + one.Place + "): " + one.For +
				". It begins on " + date.WithYear(holdsFrom(time.Time{}, now)) + "."}
		}
		failed = append(failed, main.NoteHelpers(helpers))
	}
	return errors.Join(failed...)
}

// tellMany sends, beside whoever asks for it, the emails to many that are due and were not tried
// more than tried times. Only one such pass of a kind goes on at a time.
func (b *Background) tellMany(ctx context.Context, tried int) {
	if b.o.Accounts == nil {
		return
	}
	busy := &b.telling[0]
	if tried > 0 {
		busy = &b.telling[1]
	}
	if !busy.CompareAndSwap(false, true) {
		return
	}
	b.o.Work.Go("", func() {
		defer busy.Store(false)
		if err := b.noteAnnouncements(); err != nil {
			log.Printf("telling: %v", err)
		}
		var after service.Announcement
		for ctx.Err() == nil {
			due, err := b.o.Main.AnnouncementsDue(tried, after)
			if err != nil {
				log.Printf("telling: %v", err)
			}
			if len(due) == 0 {
				return
			}
			for _, one := range due {
				if ctx.Err() != nil {
					return
				}
				if err := b.tellOneOfMany(one, tried); err != nil {
					log.Printf("telling: user %s: %v", one.User, err)
				}
				after = one
			}
		}
	})
}

// tellOneOfMany sends one of them, as any email that goes out by itself once.
func (b *Background) tellOneOfMany(one service.Announcement, tried int) error {
	return b.tellOnce(b.o.Work, "an announcement", onceEmail{
		claim: func() (bool, error) { return b.o.Main.ClaimAnnouncement(one, b.now().Add(store.SendingFor), tried) },
		write: func() (string, email, bool, error) {
			to, so, err := b.o.Main.AnnouncedTo(one)
			return to, b.announcementEmail(one), so, err
		},
		settle:  func() error { return b.o.Main.SettleAnnouncement(one) },
		unclaim: func() error { return b.o.Main.UnclaimAnnouncement(one) },
		sent:    func() error { return b.o.Main.AnnouncementSent(one) },
		failed:  func() (int, error) { return b.o.Main.AnnouncementFailed(one) },
	}, "user "+one.User)
}

// announcementEmail is the email of one announcement.
func (b *Background) announcementEmail(n service.Announcement) email {
	a := b.o.Accounts
	switch {
	case n.Terms():
		terms := b.o.Texts[0]
		from := holdsFrom(terms.From, b.now())
		return withText(written("Our terms change on "+date.Day(from), "Our terms change",
			"The new terms hold for you from "+date.WithYear(from)+". In short: "+terms.Changed, "Read them", a.at("/terms"),
			"You don't agree? You can leave free of charge, before that day or after it."), terms)
	case n.Privacy():
		return written("Our page about privacy changes", "Our page about privacy changes", n.Text, "Read it", a.at("/privacy"), "")
	case n.Helper():
		return written("Another company will help us", "Another company will help us", n.Text, "See all of them", a.at("/data"), "")
	}
	// What whoever runs the service wrote, as it was written: nothing in it becomes a link.
	e := written(n.Subject, n.Subject, "", "", "", "")
	e.Body = []letter.Span{{Text: n.Text}}
	return e
}

// withText is an email that has a legal text in full after all else it says, so that its button
// stands before the long text.
func withText(e email, text legal.Page) email {
	if text.Text != "" {
		if e.After != "" {
			e.After += "\n\n"
		}
		e.After += text.Text
	}
	return e
}

// mailTerms sends somebody who is new, and gets no email to confirm their address, the terms
// that they accepted, so that they have a copy.
func (a *Accounts) mailTerms(u access.User) {
	a.Work.Go("email", func() {
		e := withText(written("Our terms, as you accepted them", "Our terms", "Here is your copy of the terms you accepted.", "", "", ""), a.Text)
		if err := a.mail(u.Username, e, "user "+u.ID); err != nil {
			log.Printf("an email of an account was not sent: %v", err)
		}
	})
}
